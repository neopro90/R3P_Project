package main

import (
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// procFindPIDs scans /proc/<pid>/comm and /proc/<pid>/cmdline for a process name
// without spawning an external pidof subprocess.
func procFindPIDs(name string) []string {
	target := strings.TrimSpace(name)
	if target == "" {
		return nil
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		// Non-Linux fallback
		if out, rErr := runCmd(2, "pidof", target); rErr == nil && strings.TrimSpace(out) != "" {
			return strings.Fields(out)
		}
		return nil
	}
	var pids []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid := e.Name()
		if _, pErr := strconv.Atoi(pid); pErr != nil {
			continue
		}
		if comm, cErr := os.ReadFile(filepath.Join("/proc", pid, "comm")); cErr == nil {
			if strings.TrimSpace(string(comm)) == target {
				pids = append(pids, pid)
				continue
			}
		}
		if cmdline, lErr := os.ReadFile(filepath.Join("/proc", pid, "cmdline")); lErr == nil && len(cmdline) > 0 {
			arg0 := strings.SplitN(string(cmdline), "\x00", 2)[0]
			if filepath.Base(arg0) == target {
				pids = append(pids, pid)
			}
		}
	}
	return pids
}

// procMemSummaryMB formats a free -m style summary directly from /proc/meminfo.
func procMemSummaryMB() string {
	m := memInfo()
	if len(m) == 0 {
		if out, err := runCmd(2, "free", "-m"); err == nil {
			return strings.TrimSpace(out)
		}
		return ""
	}
	totalMB := m["MemTotal"] / 1024
	freeMB := m["MemFree"] / 1024
	availMB := availableMemory(m) / 1024
	buffCacheMB := (m["Buffers"] + m["Cached"]) / 1024
	usedMB := totalMB - freeMB - buffCacheMB
	if usedMB < 0 {
		usedMB = totalMB - availMB
	}
	return fmt.Sprintf("              total        used        free  buff/cache   available\nMem:       %8d    %8d    %8d    %8d    %8d",
		totalMB, usedMB, freeMB, buffCacheMB, availMB)
}

// procDiskUsageHuman formats df -h style lines using osStatFS without spawning df.
func procDiskUsageHuman(paths ...string) string {
	if len(paths) == 0 {
		paths = []string{"/overlay", "/mnt/sda1"}
	}
	var lines []string
	for _, p := range paths {
		total, free, avail, ok := osStatFS(p)
		if !ok || total == 0 {
			continue
		}
		used := total - free
		pct := float64(used) * 100.0 / float64(total)
		lines = append(lines, fmt.Sprintf("%-14s %8s %8s %8s %5.0f%% %s",
			p, fmtBytesHuman(int64(total)), fmtBytesHuman(int64(used)), fmtBytesHuman(int64(avail)), pct, p))
	}
	if len(lines) == 0 {
		return ""
	}
	return "Mount              Size     Used    Avail  Use% Mounted on\n" + strings.Join(lines, "\n")
}

// procListeningPortsSummary parses /proc/net/tcp and /proc/net/tcp6 for LISTEN sockets (state 0A).
func procListeningPortsSummary() string {
	parseFile := func(path string, isV6 bool) []string {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		var out []string
		for i, line := range strings.Split(string(data), "\n") {
			if i == 0 {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) < 4 || fields[3] != "0A" {
				continue
			}
			parts := strings.SplitN(fields[1], ":", 2)
			if len(parts) != 2 {
				continue
			}
			portVal, err := strconv.ParseUint(parts[1], 16, 16)
			if err != nil {
				continue
			}
			ipHex, err := hex.DecodeString(parts[0])
			host := "*"
			if err == nil {
				if !isV6 && len(ipHex) == 4 {
					ip := net.IPv4(ipHex[3], ipHex[2], ipHex[1], ipHex[0])
					if !ip.IsUnspecified() {
						host = ip.String()
					}
				} else if isV6 && len(ipHex) == 16 {
					// Linux /proc/net/tcp6 stores 4 little-endian 32-bit words
					var b [16]byte
					for w := 0; w < 4; w++ {
						b[w*4+0] = ipHex[w*4+3]
						b[w*4+1] = ipHex[w*4+2]
						b[w*4+2] = ipHex[w*4+1]
						b[w*4+3] = ipHex[w*4+0]
					}
					ip := net.IP(b[:])
					if !ip.IsUnspecified() {
						host = "[" + ip.String() + "]"
					} else {
						host = ":::"
					}
				}
			}
			out = append(out, fmt.Sprintf("tcp %s:%d LISTEN", host, portVal))
		}
		return out
	}

	seen := map[string]bool{}
	var all []string
	for _, s := range append(parseFile("/proc/net/tcp", false), parseFile("/proc/net/tcp6", true)...) {
		if !seen[s] {
			seen[s] = true
			all = append(all, s)
		}
	}
	sort.Strings(all)
	return strings.Join(all, "\n")
}
