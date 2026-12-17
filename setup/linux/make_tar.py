# 打包辅助：把目录打成 tar.gz，并保证 Linux 侧的可执行权限。
# Windows 的 tar（bsdtar）不会给文件设置执行位，解压后 install.sh / 二进制都不可执行；
# 这里用 python tarfile 显式指定 mode：无扩展名的文件（二进制）与 .sh 一律 0755，其余 0644。
# 用法：python make_tar.py <源目录> <输出.tar.gz> <顶层目录名>
import sys, os, tarfile, time

src, out, top = sys.argv[1], sys.argv[2], sys.argv[3]
if os.path.exists(out):
    os.remove(out)

def mode_for(rel, is_dir):
    if is_dir:
        return 0o755
    name = os.path.basename(rel)
    if "." not in name or name.endswith(".sh"):
        return 0o755
    return 0o644

now = int(time.time())
with tarfile.open(out, "w:gz") as tf:
    for dirpath, dirnames, names in os.walk(src):
        for n in sorted(dirnames + names, key=str.lower):
            full = os.path.join(dirpath, n)
            rel = os.path.relpath(full, src).replace(os.sep, "/")
            arcname = f"{top}/{rel}"
            is_dir = os.path.isdir(full)
            ti = tarfile.TarInfo(arcname)
            ti.mode = mode_for(rel, is_dir)
            ti.uid = ti.gid = 0
            ti.uname = ti.gname = "root"
            ti.mtime = now
            if is_dir:
                ti.type = tarfile.DIRTYPE
                ti.size = 0
                tf.addfile(ti)
            else:
                ti.size = os.path.getsize(full)
                with open(full, "rb") as fh:
                    tf.addfile(ti, fh)
print(out)
