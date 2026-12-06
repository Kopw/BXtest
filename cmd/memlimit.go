package cmd

import (
	"bufio"
	"os"
	"runtime/debug"
	"strconv"
	"strings"

	log "github.com/sirupsen/logrus"
)

// memLimitPercent is the share of physical memory used as the Go soft memory
// limit when GOMEMLIMIT is not set. Nodes run on 0.5–2 GiB machines next to
// other services; a soft limit makes the GC collect harder before the kernel
// OOM killer has to step in, without capping the heap the way a hard limit would.
const memLimitPercent = 50

func setDefaultMemoryLimit() {
	if os.Getenv("GOMEMLIMIT") != "" {
		return
	}
	total := memTotalBytes()
	if total <= 0 {
		return
	}
	limit := total / 100 * memLimitPercent
	debug.SetMemoryLimit(limit)
	log.Infof("Go soft memory limit set to %d MiB (%d%% of RAM)", limit>>20, memLimitPercent)
}

// memTotalBytes reads MemTotal from /proc/meminfo; it returns 0 where that is unavailable.
func memTotalBytes() int64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		fields := strings.Fields(s.Text())
		if len(fields) >= 2 && fields[0] == "MemTotal:" {
			kb, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil {
				return 0
			}
			return kb << 10
		}
	}
	return 0
}
