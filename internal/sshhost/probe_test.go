package sshhost

import (
	"math"
	"testing"
)

func TestParseProcStatAndComputeCPU(t *testing.T) {
	s1, ok := ParseProcStat("cpu  1000 0 200 8000 100 0 0 0 0 0\ncpu0 500 0 100 4000 50 0 0 0 0 0\n")
	if !ok {
		t.Fatal("expected ParseProcStat to succeed")
	}
	s2, ok := ParseProcStat("cpu  1250 0 250 8400 200 0 0 0 0 0\n")
	if !ok {
		t.Fatal("expected second ParseProcStat to succeed")
	}
	// total delta = 250+50+400+100 = 800; active delta = 300 (37.5%); iowait = 100 (12.5%)
	cpu, iow := ComputeCPUPercent(s1, s2)
	if math.Abs(cpu-37.5) > 0.01 {
		t.Fatalf("cpu = %.2f, want 37.50", cpu)
	}
	if math.Abs(iow-12.5) > 0.01 {
		t.Fatalf("iowait = %.2f, want 12.50", iow)
	}
}

func TestParseProcMeminfo(t *testing.T) {
	sample := `MemTotal:        8000000 kB
MemFree:         1000000 kB
MemAvailable:    2600000 kB
Buffers:          400000 kB
Cached:          1200000 kB
SwapTotal:       2000000 kB
SwapFree:        1872000 kB
`
	total, used, avail, cached, swapTotal, swapUsed := ParseProcMeminfo(sample)
	if total != 8000000*1024 {
		t.Fatalf("total=%d", total)
	}
	if used != 5400000*1024 {
		t.Fatalf("used=%d", used)
	}
	if avail != 2600000*1024 {
		t.Fatalf("avail=%d", avail)
	}
	if cached != 1600000*1024 {
		t.Fatalf("cached=%d", cached)
	}
	if swapTotal != 2000000*1024 || swapUsed != 128000*1024 {
		t.Fatalf("swap=%d/%d", swapUsed, swapTotal)
	}
}

func TestParseDFOutputDistros(t *testing.T) {
	// Mix of Ubuntu, RHEL, and Alpine POSIX df -P -k output.
	sample := `Filesystem     1024-blocks      Used Available Capacity Mounted on
tmpfs               819200      1200    818000       1% /run
/dev/sda1         83886080  73819750  10066330      88% /
/dev/sdb1         41943040  26004684  15938356      62% /var/lib/docker
overlay           83886080  73819750  10066330      88% /var/lib/docker/overlay2/abc/merged
/dev/loop0          128000    128000         0     100% /snap/core22/100
`
	disks := ParseDFOutput(sample)
	if len(disks) != 2 {
		t.Fatalf("expected 2 real mounts, got %d: %+v", len(disks), disks)
	}
	if disks[0].Mount != "/" || disks[0].UsedPct != 88 {
		t.Fatalf("unexpected disk[0]: %+v", disks[0])
	}
	if disks[1].Mount != "/var/lib/docker" || disks[1].UsedPct != 62 {
		t.Fatalf("unexpected disk[1]: %+v", disks[1])
	}
}

func TestParseSystemctlUnits(t *testing.T) {
	sample := `nginx.service loaded active running A high performance web server
payments-worker.service loaded failed failed Payments webhook worker
postgresql@16-main.service loaded active running PostgreSQL Cluster 16-main
● broken.service loaded failed failed Broken daemon
`
	units := ParseSystemctlUnits(sample)
	if len(units) != 4 {
		t.Fatalf("expected 4 units, got %d", len(units))
	}
	// Failed units must sort first.
	if units[0].ActiveState != "failed" || units[1].ActiveState != "failed" {
		t.Fatalf("expected failed units first, got %+v", units)
	}
	if units[2].Name != "nginx.service" {
		t.Fatalf("expected nginx.service third, got %+v", units[2])
	}
}

func TestParseSSAndProcNetTCP(t *testing.T) {
	ssOut := `State  Recv-Q Send-Q Local Address:Port Peer Address:Port Process
LISTEN 0      128    127.0.0.1:5432     0.0.0.0:*         users:(("postgres",pid=1120,fd=6))
LISTEN 0      511    0.0.0.0:443        0.0.0.0:*         users:(("nginx",pid=904,fd=8))
LISTEN 0      128    [::1]:6379         [::]:*            users:(("redis-server",pid=1301,fd=7))
`
	ports := ParseSSOutput(ssOut)
	if len(ports) != 3 {
		t.Fatalf("expected 3 ports, got %d: %+v", len(ports), ports)
	}
	if ports[0].Port != 443 || !ports[0].Public || ports[0].Process != "nginx" {
		t.Fatalf("unexpected port[0]: %+v", ports[0])
	}
	if ports[1].Port != 5432 || ports[1].Public || ports[1].Process != "postgres" {
		t.Fatalf("unexpected port[1]: %+v", ports[1])
	}
	bridges := DetectBridges(ports, "RW")
	if len(bridges) != 3 {
		t.Fatalf("expected postgres, redis, docker bridges; got %+v", bridges)
	}

	// Alpine /proc/net/tcp fallback without ss.
	procTCP := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:1538 00000000:0000 0A 00000000:00000000 00:00000000 00000000   100        0 12345 1 0000000000000000 100 0 0 10 0
   1: 00000000:0050 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 12346 1 0000000000000000 100 0 0 10 0
   2: 0100007F:9999 0100007F:1538 01 00000000:00000000 00:00000000 00000000   100        0 12347 1 0000000000000000 100 0 0 10 0
`
	fallback := ParseProcNetTCP(procTCP, false)
	if len(fallback) != 2 {
		t.Fatalf("expected 2 LISTEN ports from /proc/net/tcp, got %d: %+v", len(fallback), fallback)
	}
	if fallback[0].BindAddr != "127.0.0.1" || fallback[0].Port != 5432 || fallback[0].Public {
		t.Fatalf("unexpected fallback[0]: %+v", fallback[0])
	}
	if fallback[1].BindAddr != "0.0.0.0" || fallback[1].Port != 80 || !fallback[1].Public {
		t.Fatalf("unexpected fallback[1]: %+v", fallback[1])
	}
}

func TestValidateUnitNameRejectsInjection(t *testing.T) {
	if err := ValidateUnitName("postgresql@16-main.service"); err != nil {
		t.Fatalf("valid unit rejected: %v", err)
	}
	for _, bad := range []string{"", "nginx; rm -rf /", "foo && bar", "$(whoami)", "unit\nbar"} {
		if err := ValidateUnitName(bad); err == nil {
			t.Fatalf("expected error for unsafe unit %q", bad)
		}
	}
}

func TestParseTopProcessesAndCPUBreakdown(t *testing.T) {
	prev := CPUStat{User: 100, System: 50, Idle: 800, IOWait: 50}
	curr := CPUStat{User: 130, System: 70, Idle: 840, IOWait: 60}
	total, user, sys, io := ComputeCPUBreakdown(prev, curr)
	if total < 49.9 || total > 50.1 {
		t.Fatalf("total CPU = %.2f, want ~50", total)
	}
	if user < 29.9 || user > 30.1 || sys < 19.9 || sys > 20.1 || io < 9.9 || io > 10.1 {
		t.Fatalf("breakdown user=%.2f sys=%.2f io=%.2f", user, sys, io)
	}

	psOut := `  PID COMMAND         %CPU %MEM   RSS
 1234 postgres        18.5  4.2 131072
  901 nginx            1.2  0.4  16384
`
	procs := ParseTopProcesses(psOut)
	if len(procs) != 2 {
		t.Fatalf("expected 2 processes, got %d: %+v", len(procs), procs)
	}
	if procs[0].PID != 1234 || procs[0].Command != "postgres" || procs[0].RSSBytes != 131072*1024 {
		t.Fatalf("unexpected proc[0]: %+v", procs[0])
	}
}
