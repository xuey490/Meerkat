// Meerkat Monitor 进程守护辅助类型。
//
// 由 supervise.ps1 在启动时用 Add-Type 编译加载，只依赖 .NET Framework（Windows 自带）。
// 注意：Windows PowerShell 5.1 内置的 C# 编译器只支持 C# 5 语法，这里不能使用
// 字符串插值（$"..."）、nameof、?.、表达式体成员等新语法。
//
// 三个类型：
//   RollingLog   - 按天 + 按大小滚动的日志文件，原始字节直写，不做编码转换；
//   Pump         - 把子进程 stdout/stderr 管道里的字节搬运到 RollingLog 的后台线程；
//   Native       - Win32 调用：Ctrl+C 信号（优雅停止）与 Job Object（守护进程死亡时子进程随之退出）。
using System;
using System.Collections.Generic;
using System.Globalization;
using System.IO;
using System.Runtime.InteropServices;
using System.Threading;
using System.Threading.Tasks;

namespace Meerkat
{
    public sealed class RollingLog : IDisposable
    {
        private readonly object gate = new object();
        private readonly string dir;
        private readonly string baseName;
        private readonly long maxBytes;
        private readonly int keepDays;
        private readonly Timer flushTimer;
        private FileStream stream;
        private string path;
        private string stamp;
        private int sequence;
        private long written;
        private bool disposed;

        public RollingLog(string dir, string baseName, long maxBytes, int keepDays)
        {
            this.dir = dir;
            this.baseName = baseName;
            this.maxBytes = maxBytes <= 0 ? 50L * 1024 * 1024 : maxBytes;
            this.keepDays = keepDays <= 0 ? 14 : keepDays;
            Directory.CreateDirectory(dir);
            this.Open(DateTime.Now, 0);
            this.CleanOld();
            // 每秒落盘一次：既保证 tail 能及时看到新日志，又不必每行都同步写磁盘。
            this.flushTimer = new Timer(FlushCallback, null, 1000, 1000);
        }

        public string CurrentPath
        {
            get { lock (this.gate) { return this.path; } }
        }

        public void Write(byte[] buffer, int offset, int count)
        {
            if (buffer == null || count <= 0)
            {
                return;
            }
            lock (this.gate)
            {
                if (this.disposed || this.stream == null)
                {
                    return;
                }
                this.stream.Write(buffer, offset, count);
                this.written += count;
                string today = Today();
                if (!string.Equals(today, this.stamp, StringComparison.Ordinal))
                {
                    this.stream.Dispose();
                    this.sequence = 0;
                    this.Open(DateTime.Now, 0);
                    this.CleanOld();
                }
                else if (this.written >= this.maxBytes)
                {
                    this.stream.Dispose();
                    this.Open(DateTime.Now, this.sequence + 1);
                }
            }
        }

        public void Dispose()
        {
            lock (this.gate)
            {
                if (this.disposed)
                {
                    return;
                }
                this.disposed = true;
                this.flushTimer.Dispose();
                if (this.stream != null)
                {
                    this.stream.Dispose();
                    this.stream = null;
                }
            }
            GC.SuppressFinalize(this);
        }

        private static string Today()
        {
            return DateTime.Now.ToString("yyyyMMdd", CultureInfo.InvariantCulture);
        }

        private void Open(DateTime now, int sequence)
        {
            this.stamp = now.ToString("yyyyMMdd", CultureInfo.InvariantCulture);
            string name = this.sequence_suffix(sequence);
            this.path = Path.Combine(this.dir, name);
            FileInfo info = new FileInfo(this.path);
            this.written = info.Exists ? info.Length : 0;
            this.sequence = sequence;
            this.stream = new FileStream(this.path, FileMode.Append, FileAccess.Write, FileShare.Read, 65536, FileOptions.None);
        }

        private string sequence_suffix(int sequence)
        {
            // 文件名：<baseName>-yyyyMMdd.log，超过大小后依次为 -1.log、-2.log …
            if (sequence <= 0)
            {
                return this.baseName + "-" + this.stamp + ".log";
            }
            return this.baseName + "-" + this.stamp + "-" + sequence.ToString(CultureInfo.InvariantCulture) + ".log";
        }

        private void CleanOld()
        {
            try
            {
                DateTime cutoff = DateTime.Now.AddDays(-this.keepDays);
                string pattern = this.baseName + "-*.log";
                string[] files = Directory.GetFiles(this.dir, pattern);
                foreach (string file in files)
                {
                    // 当前正在写的文件不参与清理（例如守护进程跨天未重启时）。
                    if (string.Equals(file, this.path, StringComparison.OrdinalIgnoreCase))
                    {
                        continue;
                    }
                    FileInfo info = new FileInfo(file);
                    if (info.Exists && info.LastWriteTimeUtc < cutoff.ToUniversalTime())
                    {
                        try
                        {
                            info.Delete();
                        }
                        catch (IOException)
                        {
                            // 文件被占用时留到下次再清理。
                        }
                        catch (UnauthorizedAccessException)
                        {
                            // 同上。
                        }
                    }
                }
            }
            catch (IOException)
            {
                // 清理失败不影响主流程。
            }
            catch (UnauthorizedAccessException)
            {
                // 同上。
            }
        }

        private void FlushCallback(object state)
        {
            lock (this.gate)
            {
                if (!this.disposed && this.stream != null)
                {
                    try
                    {
                        this.stream.Flush();
                    }
                    catch (IOException)
                    {
                        // 磁盘异常时忽略，下次再试。
                    }
                    catch (ObjectDisposedException)
                    {
                        // 与 Dispose 竞争，忽略。
                    }
                }
            }
        }
    }

    public static class Pump
    {
        public static Task Copy(Stream source, RollingLog log)
        {
            return Task.Factory.StartNew(delegate
            {
                byte[] buffer = new byte[65536];
                try
                {
                    while (true)
                    {
                        int read = source.Read(buffer, 0, buffer.Length);
                        if (read <= 0)
                        {
                            break;
                        }
                        log.Write(buffer, 0, read);
                    }
                }
                catch (IOException)
                {
                    // 子进程退出后管道关闭，属正常结束。
                }
                catch (ObjectDisposedException)
                {
                    // 同上。
                }
                catch (AggregateException)
                {
                    // 同上。
                }
            }, TaskCreationOptions.LongRunning);
        }
    }

    public static class Native
    {
        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern bool FreeConsole();

        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern bool AttachConsole(uint dwProcessId);

        [DllImport("kernel32.dll", SetLastError = true, EntryPoint = "SetConsoleCtrlHandler")]
        private static extern bool SetConsoleCtrlHandlerPtr(IntPtr handler, bool add);

        [DllImport("kernel32.dll", SetLastError = true, EntryPoint = "SetConsoleCtrlHandler")]
        [return: MarshalAs(UnmanagedType.Bool)]
        private static extern bool SetConsoleCtrlHandler(HandlerRoutine handler, bool add);

        [UnmanagedFunctionPointerAttribute(CallingConvention.Winapi)]
        private delegate uint HandlerRoutine(uint ctrlType);

        [DllImport("kernel32.dll", SetLastError = true)]
        [return: MarshalAs(UnmanagedType.Bool)]
        private static extern bool GenerateConsoleCtrlEvent(uint dwCtrlEvent, uint dwProcessGroupId);

        [DllImport("kernel32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
        private static extern IntPtr CreateJobObject(IntPtr lpJobAttributes, string lpName);

        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern bool SetInformationJobObject(IntPtr hJob, int infoClass, ref JOBOBJECT_EXTENDED_LIMIT_INFORMATION info, int length);

        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern bool AssignProcessToJobObject(IntPtr hJob, IntPtr hProcess);

        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern bool CloseHandle(IntPtr hJob);

        [StructLayout(LayoutKind.Sequential)]
        private struct JOBOBJECT_BASIC_LIMIT_INFORMATION
        {
            public long PerProcessUserTimeLimit;
            public long PerJobUserTimeLimit;
            public uint LimitFlags;
            public UIntPtr MinimumWorkingSetSize;
            public UIntPtr MaximumWorkingSetSize;
            public uint ActiveProcessLimit;
            public UIntPtr Affinity;
            public uint PriorityClass;
            public uint SchedulingClass;
        }

        // JOB_OBJECT_LIMIT_KILL_ON_JOB_OBJECT_CLOSE：最后一个句柄关闭时结束作业内全部进程。
        // 该标志只能通过 JobObjectExtendedLimitInformation（类 9）设置，用基本结构（类 2）会被拒绝。
        private const uint JobObjectLimitKillOnJobClose = 0x2000;
        private const int JobObjectExtendedLimitInformationClass = 9;

        [StructLayout(LayoutKind.Sequential)]
        private struct IO_COUNTERS
        {
            public ulong ReadOperationCount;
            public ulong WriteOperationCount;
            public ulong OtherOperationCount;
            public ulong ReadTransferCount;
            public ulong WriteTransferCount;
            public ulong OtherTransferCount;
        }

        [StructLayout(LayoutKind.Sequential)]
        private struct JOBOBJECT_EXTENDED_LIMIT_INFORMATION
        {
            public JOBOBJECT_BASIC_LIMIT_INFORMATION BasicLimitInformation;
            public IO_COUNTERS IoInfo;
            public UIntPtr ProcessMemoryLimit;
            public UIntPtr JobMemoryLimit;
            public UIntPtr PeakProcessMemoryUsed;
            public UIntPtr PeakJobMemoryUsed;
        }

        // 需要在守护进程整个生命周期内保持打开的 Job 句柄。
        private static IntPtr jobHandle = IntPtr.Zero;

        // 必须保存为静态字段，否则委托会被 GC 回收，回调时进程会崩溃。
        private static HandlerRoutine ignoreAll = IgnoreAll;

        private static uint IgnoreAll(uint ctrlType)
        {
            return 1;
        }

        // SendCtrlBreak 向目标进程所在的控制台投递 Ctrl+Break，用于让控制台程序优雅退出。
        //
        // 为什么是 Ctrl+Break 而不是 Ctrl+C：子进程会继承父进程"忽略 Ctrl+C"的属性，
        // 而 PowerShell 宿主默认就带这个属性，于是守护进程拉起的子进程一律收不到 Ctrl+C；
        // Ctrl+Break 不受该属性影响。Go 程序把两者都映射为 os.Interrupt，nginx 则对应
        // 优雅退出（ngx_quit），正好符合需要。
        //
        // 必须在独立的短生命周期进程里调用（本函数会先脱离调用者自己的控制台）。
        // 返回 0 表示成功，否则为 Win32 错误码。
        public static int SendCtrlBreak(uint processId)
        {
            FreeConsole();
            if (!AttachConsole(processId))
            {
                return Marshal.GetLastWin32Error();
            }
            // 让本进程忽略全部控制台信号，信号只作用于目标控制台里的其它进程。
            SetConsoleCtrlHandlerPtr(IntPtr.Zero, true);
            SetConsoleCtrlHandler(ignoreAll, true);
            bool ok = GenerateConsoleCtrlEvent(1, 0);
            int error = ok ? 0 : Marshal.GetLastWin32Error();
            Thread.Sleep(300);
            FreeConsole();
            return error;
        }

        // KillChildrenOnExit 把子进程放进"句柄关闭即结束"的 Job：
        // 守护进程无论以何种方式消失（被 Task Scheduler 结束、自身崩溃），子进程都不会成为孤儿。
        // 返回 false 表示系统不支持嵌套 Job（Windows 8 之前的系统），调用方按无 Job 继续运行。
        public static bool KillChildrenOnExit(IntPtr processHandle)
        {
            if (jobHandle == IntPtr.Zero)
            {
                jobHandle = CreateJobObject(IntPtr.Zero, null);
                if (jobHandle == IntPtr.Zero)
                {
                    return false;
                }
                JOBOBJECT_EXTENDED_LIMIT_INFORMATION info = new JOBOBJECT_EXTENDED_LIMIT_INFORMATION();
                info.BasicLimitInformation.LimitFlags = JobObjectLimitKillOnJobClose;
                int length = Marshal.SizeOf(typeof(JOBOBJECT_EXTENDED_LIMIT_INFORMATION));
                if (!SetInformationJobObject(jobHandle, JobObjectExtendedLimitInformationClass, ref info, length))
                {
                    CloseHandle(jobHandle);
                    jobHandle = IntPtr.Zero;
                    return false;
                }
            }
            return AssignProcessToJobObject(jobHandle, processHandle);
        }
    }
}
