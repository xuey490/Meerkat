package remote

import "testing"

func TestParseLinuxSystemProcesses(t *testing.T) {
	output := `    1       0 root     11.6  0.1 12384 Ss   /sbin/init auto noprompt
    2       0 root      0.0  0.0     0 S    [kthreadd]
 3874    1334 root      9.6  4.2 512000 Sl   /usr/bin/java -jar /opt/app.jar
 5978    1334 fsadmin   5.0  1.2 102400 S    /usr/bin/java -jar /opt/other.jar`
	list := parseLinuxSystemProcesses(output)
	if len(list) != 4 {
		t.Fatalf("want 4 processes, got %d", len(list))
	}
	// 按内存降序：3874 排第一
	if list[0].PID != 3874 || list[0].Name != "java" || list[0].Kind != "app" || list[0].Status != "sleeping" {
		t.Fatalf("unexpected first process: %+v", list[0])
	}
	if list[0].MemPerc != 4.2 || list[0].RSSBytes != 512000*1024 {
		t.Fatalf("unexpected mem fields: %+v", list[0])
	}
	// kthreadd 归为系统进程
	var kernel *SystemProcess
	for i := range list {
		if list[i].PID == 2 {
			kernel = &list[i]
		}
	}
	if kernel == nil || kernel.Kind != "system" || kernel.Name != "kthreadd" {
		t.Fatalf("kthreadd should be system: %+v", kernel)
	}
}

func TestParseLinuxSystemNetwork(t *testing.T) {
	output := `#T1
1000000000
#DEV1
    lo: 1000 1 0 0 0 0 0 0 2000 2 0 0 0 0 0 0
 ens33: 10000 10 0 0 0 0 0 0 20000 20 0 0 0 0 0 0
#T2
3000000000
#DEV2
    lo: 3000 3 0 0 0 0 0 0 4000 4 0 0 0 0 0 0
 ens33: 12000 12 0 0 0 0 0 0 25000 25 0 0 0 0 0 0
#LINK
1: lo: <LOOPBACK,UP,LOWER_UP> mtu 65536 qdisc noqueue state UNKNOWN\    link/loopback 00:00:00:00:00:00 brd 00:00:00:00:00:00
2: ens33: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500 qdisc fq_codel state UP\    link/ether 00:0c:29:88:5c:36 brd ff:ff:ff:ff:ff:ff
#ADDR
1: lo    inet 127.0.0.1/8 scope host lo\       valid_lft forever
1: lo    inet6 ::1/128 scope host \       valid_lft forever
2: ens33    inet 192.168.1.18/24 brd 192.168.1.255 scope global ens33\       valid_lft forever
2: ens33    inet6 fe80::a849:86f4:97dd:a70b/64 scope link \       valid_lft forever
#ROUTE
default via 192.168.1.1 dev ens33 proto static metric 100 
192.168.1.0/24 dev ens33 proto kernel scope link src 192.168.1.18 metric 100 
`
	net := parseLinuxSystemNetwork(output)
	if len(net.Interfaces) != 2 {
		t.Fatalf("want 2 interfaces, got %d", len(net.Interfaces))
	}
	var ens *SystemNetworkInterface
	for i := range net.Interfaces {
		if net.Interfaces[i].Name == "ens33" {
			ens = &net.Interfaces[i]
		}
	}
	if ens == nil || !ens.Up || ens.MAC != "00:0C:29:88:5C:36" {
		t.Fatalf("unexpected ens33: %+v", ens)
	}
	if len(ens.IPv4) != 1 || ens.IPv4[0] != "192.168.1.18/24" {
		t.Fatalf("unexpected ipv4: %+v", ens.IPv4)
	}
	// 2 秒采样：rx +2000/2s = 1000 B/s，tx +5000/2s = 2500 B/s
	if ens.RxRateBps != 1000 || ens.TxRateBps != 2500 {
		t.Fatalf("unexpected rate: rx=%v tx=%v", ens.RxRateBps, ens.TxRateBps)
	}
	if len(net.Routes) != 2 {
		t.Fatalf("want 2 routes, got %d", len(net.Routes))
	}
	if net.Routes[0].Destination != "0.0.0.0" || net.Routes[0].Mask != "0.0.0.0" || net.Routes[0].Gateway != "192.168.1.1" || net.Routes[0].Metric != 100 {
		t.Fatalf("unexpected default route: %+v", net.Routes[0])
	}
	if net.Routes[1].Destination != "192.168.1.0" || net.Routes[1].Mask != "255.255.255.0" {
		t.Fatalf("unexpected route: %+v", net.Routes[1])
	}
}

func TestParseLinuxSystemPorts(t *testing.T) {
	output := `udp    UNCONN    0         0                  0.0.0.0:5353         0.0.0.0:*     users:(("avahi-daemon",pid=897,fd=12))
udp    UNCONN    0         0            127.0.0.53%lo:53           0.0.0.0:*     users:(("systemd-resolve",pid=842,fd=12))
tcp    LISTEN    0         128                0.0.0.0:22           0.0.0.0:*     users:(("sshd",pid=99113,fd=3),("sshd",pid=99113,fd=4))
tcp    LISTEN    0         128                   [::]:22              [::]:*     users:(("sshd",pid=99113,fd=4))`
	ports := parseLinuxSystemPorts(output)
	if len(ports) != 4 {
		t.Fatalf("want 4 ports, got %d: %+v", len(ports), ports)
	}
	// 排序后：22 tcp, 22 tcp(::), 53 udp, 5353 udp
	if ports[0].Port != 22 || ports[0].Protocol != "tcp" || ports[0].Address != "0.0.0.0" || ports[0].Process != "sshd" || ports[0].PID != 99113 {
		t.Fatalf("unexpected port[0]: %+v", ports[0])
	}
	if ports[1].Address != "::" {
		t.Fatalf("unexpected ipv6 addr: %+v", ports[1])
	}
	if ports[2].Port != 53 || ports[2].Address != "127.0.0.53" || ports[2].Process != "systemd-resolve" {
		t.Fatalf("unexpected port[2]: %+v", ports[2])
	}
}

func TestParseLinuxSystemDisks(t *testing.T) {
	output := `文件系统       类型            1-块        已用        可用 配额 挂载点
udev           devtmpfs  6265835520           0  6265835520   0% /dev
tmpfs          tmpfs     1263316992     2727936  1260589056   1% /run
/dev/sda5      ext4     73263431680 31291650048 38760919040  45% /
/dev/sda1      vfat       535805952     8192   535797760   0% /boot/efi`
	disks := parseLinuxSystemDisks(output)
	if len(disks) != 2 {
		t.Fatalf("want 2 real disks (pseudo fs filtered), got %d: %+v", len(disks), disks)
	}
	if disks[0].Device != "/dev/sda5" || disks[0].MountPoint != "/" || disks[0].FSType != "ext4" || disks[0].TotalBytes != 73263431680 {
		t.Fatalf("unexpected disk: %+v", disks[0])
	}
	if disks[0].UsagePercent < 42 || disks[0].UsagePercent > 43 {
		t.Fatalf("unexpected usage: %v", disks[0].UsagePercent)
	}
}

func TestParseLinuxSystemUsersAndGroups(t *testing.T) {
	users := parseLinuxSystemUsers(`root:x:0:0:root:/root:/bin/bash
daemon:x:1:1:daemon:/usr/sbin:/usr/sbin/nologin
vm3:x:1000:1000:vm3,,,:/home/vm3:/bin/bash`)
	if len(users) != 3 {
		t.Fatalf("want 3 users, got %d", len(users))
	}
	if users[0].Username != "root" || users[0].Disabled || !users[0].System {
		t.Fatalf("unexpected root: %+v", users[0])
	}
	if !users[1].Disabled || users[2].Disabled || users[2].System || users[2].Home != "/home/vm3" {
		t.Fatalf("unexpected users: %+v", users)
	}
	groups := parseLinuxSystemGroups(`root:x:0:
sudo:x:27:vm3,ops
docker:x:999:`)
	if len(groups) != 3 {
		t.Fatalf("want 3 groups, got %d", len(groups))
	}
	if groups[1].Name != "sudo" || groups[1].GID != "27" || len(groups[1].Members) != 2 || groups[1].Members[1] != "ops" {
		t.Fatalf("unexpected group: %+v", groups[1])
	}
}

func TestParseWindowsSystemPayloads(t *testing.T) {
	procs, err := parseWindowsSystemProcesses(`[{"pid":4,"name":"System","kind":"system","user":"SYSTEM","memPercent":0.1,"rssBytes":1024,"status":"running","command":""}]`)
	if err != nil || len(procs) != 1 || procs[0].PID != 4 || procs[0].Kind != "system" {
		t.Fatalf("unexpected procs: %+v err=%v", procs, err)
	}
	net, err := parseWindowsSystemNetwork(`{"interfaces":[{"name":"Ethernet","mac":"30:9c:23:cd:04:93","ipv4":["192.168.1.14/24"],"ipv6":[],"rxRateBps":976,"txRateBps":18020,"up":true}],"routes":[{"destination":"0.0.0.0/0","gateway":"192.168.1.1","metric":25,"iface":"Ethernet"}]}`)
	if err != nil || len(net.Interfaces) != 1 || net.Interfaces[0].MAC != "30:9C:23:CD:04:93" {
		t.Fatalf("unexpected network: %+v err=%v", net, err)
	}
	if len(net.Routes) != 1 || net.Routes[0].Destination != "0.0.0.0" || net.Routes[0].Mask != "0.0.0.0" {
		t.Fatalf("unexpected route: %+v", net.Routes)
	}
	ports, err := parseWindowsSystemPorts(`[{"port":80,"protocol":"tcp","process":"httpd","pid":4916,"address":"0.0.0.0"}]`)
	if err != nil || len(ports) != 1 || ports[0].Process != "httpd" {
		t.Fatalf("unexpected ports: %+v err=%v", ports, err)
	}
	disks, err := parseWindowsSystemDisks(`[{"device":"C:","mountPoint":"C:","fsType":"NTFS","totalBytes":100,"usedBytes":90,"usagePercent":90}]`)
	if err != nil || len(disks) != 1 || disks[0].UsagePercent != 90 {
		t.Fatalf("unexpected disks: %+v err=%v", disks, err)
	}
	users, err := parseWindowsSystemUsers(`[{"username":"Administrator","uid":"S-1-5-21-1","gid":"","home":"","shell":"","description":"","disabled":false,"system":false}]`)
	if err != nil || len(users) != 1 || users[0].Username != "Administrator" {
		t.Fatalf("unexpected users: %+v err=%v", users, err)
	}
	groups, err := parseWindowsSystemGroups(`[{"name":"Administrators","gid":"S-1-5-32-544","members":["Administrator"]}]`)
	if err != nil || len(groups) != 1 || len(groups[0].Members) != 1 {
		t.Fatalf("unexpected groups: %+v err=%v", groups, err)
	}
}
