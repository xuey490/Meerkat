package perception

import (
	"strings"
	"time"
)

// parsePkgLogEvent 解析一行包管理日志，返回包名、动作、描述与日志时间。
//
// dpkg: 2026-12-14 22:00:00 upgrade openssl:amd64 3.0.11-1 3.0.13-1
// dnf:  2026-12-14T22:00:00+0800 Upgraded openssl-3.0.11-1.el9.x86_64 ...
func parsePkgLogEvent(line string) (pkg, action, desc string, at time.Time, ok bool) {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) < 3 {
		return "", "", "", time.Time{}, false
	}
	if len(fields) >= 5 {
		act := fields[2]
		if act == "install" || act == "upgrade" || act == "remove" || act == "purge" {
			pkg = fields[3]
			if i := strings.Index(pkg, ":"); i > 0 {
				pkg = pkg[:i]
			}
			from, to := "", ""
			if len(fields) >= 6 {
				from, to = fields[4], fields[5]
			}
			desc = act
			if from != "" && to != "" && from != "<none>" && to != "<none>" {
				desc = act + " " + from + " → " + to
			} else if to != "" && to != "<none>" {
				desc = act + " " + to
			} else if from != "" && from != "<none>" {
				desc = act + " " + from
			}
			at = parsePkgLogTime(fields[0] + " " + fields[1])
			return pkg, act, desc, at, true
		}
	}
	limit := len(fields)
	if limit > 4 {
		limit = 4
	}
	for _, word := range fields[:limit] {
		switch word {
		case "Upgrade", "Upgraded":
			action = "upgrade"
		case "Install", "Installed":
			action = "install"
		case "Erase", "Erased", "Removed":
			action = "remove"
		}
		if action != "" {
			break
		}
	}
	if action == "" {
		return "", "", "", time.Time{}, false
	}
	pkg = fields[2]
	if i := strings.Index(pkg, "-"); i > 0 {
		pkg = pkg[:i]
	}
	at = parsePkgLogTime(fields[0])
	return pkg, action, action + " " + pkg, at, true
}

// parsePkgLogTime 解析 dpkg/dnf 日志时间戳（失败返回零值，由调用方回退当前时间）。
func parsePkgLogTime(raw string) time.Time {
	for _, layout := range []string{
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05-0700",
		"2006-01-02T15:04:05Z07:00",
	} {
		if t, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return t
		}
	}
	return time.Time{}
}
