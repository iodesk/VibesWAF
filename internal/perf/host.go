package perf

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// defaultHostSamples keeps 30 minutes of 10s samples.
const defaultHostSamples = 180

// HostSample is one host/process observation.
type HostSample struct {
	TS          time.Time `json:"ts"`
	CPUBusyPct  float64   `json:"cpu_busy_pct"`
	IOWaitPct   float64   `json:"iowait_pct"`
	StealPct    float64   `json:"steal_pct"`
	Load1       float64   `json:"load1"`
	SwapInPage  uint64    `json:"swap_in_pages"`
	SwapOutPage uint64    `json:"swap_out_pages"`
	RSSBytes    uint64    `json:"rss_bytes"`
	Goroutines  int       `json:"goroutines"`
	NumGC       uint32    `json:"num_gc"`
	GCPauseMS   float64   `json:"gc_pause_ms"`
	FDs         int       `json:"fds"`
	UptimeS     float64   `json:"uptime_s"`

	// Go scheduler latency for this interval, from runtime/metrics
	// ("/sched/latencies:seconds"): how long goroutines waited to be run.
	SchedSamples uint64  `json:"sched_samples"`
	SchedP99MS   float64 `json:"sched_p99_ms"`
	SchedMaxMS   float64 `json:"sched_max_ms"`

	// ProcessCPUPct is this process's own CPU usage during the interval, in
	// percent of one core. It separates "the WAF is busy" from "the machine is
	// busy with something else".
	ProcessCPUPct float64 `json:"process_cpu_pct"`

	// VoluntaryCtxSw and InvoluntaryCtxSw are context-switch counts for this
	// process during the interval, read from /proc/self/status. A spike in
	// involuntary switches while Redis stage timings are high points to the
	// scheduler preempting the goroutine mid-operation (hypothesis B).
	VoluntaryCtxSw   uint64 `json:"voluntary_ctxsw"`
	InvoluntaryCtxSw uint64 `json:"involuntary_ctxsw"`

	// CgroupNrThrottled and CgroupThrottledUS are the CPU quota throttling
	// counters from /sys/fs/cgroup/cpu.stat (cgroup v2). When non-zero, the
	// process was denied CPU time by the container runtime — a direct cause of
	// scheduler stalls that appear as stage latency spikes.
	CgroupNrThrottled uint64 `json:"cgroup_nr_throttled"`
	CgroupThrottledUS uint64 `json:"cgroup_throttled_us"`

	// sched carries the raw histogram so the next sample can diff it.
	sched schedSnapshot
}

// cpuTimes holds the raw /proc/stat counters used to compute deltas.
type cpuTimes struct {
	busy   uint64
	iowait uint64
	steal  uint64
	total  uint64
}

// procSnapshot is the previous reading needed to turn counters into rates.
type procSnapshot struct {
	cpu         cpuTimes
	swapIn      uint64
	swapOut     uint64
	gcCount     uint32
	gcPause     uint64
	procTicks   uint64
	volCtxSw    uint64
	involCtxSw  uint64
	cgThrottled uint64
	sampled     bool
	sampledAt   time.Time
	startedAt   time.Time
	sched       schedSnapshot
}

// readSelfCPUTicks reads this process's user+system jiffies from /proc/self/stat.
func readSelfCPUTicks() uint64 {
	f, err := os.Open("/proc/self/stat")
	if err != nil {
		return 0
	}
	defer f.Close()
	return parseSelfCPUTicks(f)
}

// parseSelfCPUTicks extracts utime+stime from the (comm-parenthesised) stat line.
func parseSelfCPUTicks(r io.Reader) uint64 {
	data, err := io.ReadAll(io.LimitReader(r, 4096))
	if err != nil {
		return 0
	}
	// Field 2 (comm) may contain spaces and brackets, so cut at the last ')'.
	close := strings.LastIndex(string(data), ")")
	if close < 0 {
		return 0
	}
	fields := strings.Fields(string(data)[close+1:])
	// After comm, fields[0] is state; utime is field 14, stime field 15,
	// which are indexes 11 and 12 here.
	if len(fields) < 13 {
		return 0
	}
	utime, _ := strconv.ParseUint(fields[11], 10, 64)
	stime, _ := strconv.ParseUint(fields[12], 10, 64)
	return utime + stime
}

// parseProcStat reads the aggregate cpu line of /proc/stat.
func parseProcStat(r io.Reader) (cpuTimes, error) {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)[1:]
		if len(fields) < 5 {
			return cpuTimes{}, fmt.Errorf("unexpected /proc/stat cpu line: %q", line)
		}

		var values []uint64
		for _, f := range fields {
			v, err := strconv.ParseUint(f, 10, 64)
			if err != nil {
				return cpuTimes{}, fmt.Errorf("parse /proc/stat field %q: %w", f, err)
			}
			values = append(values, v)
		}

		var total uint64
		for _, v := range values {
			total += v
		}

		// user, nice, system, idle, iowait, irq, softirq, steal
		var iowait, steal uint64
		if len(values) > 4 {
			iowait = values[4]
		}
		if len(values) > 7 {
			steal = values[7]
		}
		busy := total - values[3] - iowait - steal
		return cpuTimes{busy: busy, iowait: iowait, steal: steal, total: total}, nil
	}
	if err := scanner.Err(); err != nil {
		return cpuTimes{}, err
	}
	return cpuTimes{}, fmt.Errorf("/proc/stat has no cpu line")
}

// parseLoadavg reads the 1-minute load average of /proc/loadavg.
func parseLoadavg(r io.Reader) (float64, error) {
	data, err := io.ReadAll(io.LimitReader(r, 256))
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, fmt.Errorf("empty /proc/loadavg")
	}
	return strconv.ParseFloat(fields[0], 64)
}

// parseVmstat reads the swap-in/swap-out page counters of /proc/vmstat.
func parseVmstat(r io.Reader) (uint64, uint64, error) {
	var in, out uint64
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 2 {
			continue
		}
		switch fields[0] {
		case "pswpin":
			in, _ = strconv.ParseUint(fields[1], 10, 64)
		case "pswpout":
			out, _ = strconv.ParseUint(fields[1], 10, 64)
		}
	}
	if err := scanner.Err(); err != nil {
		return 0, 0, err
	}
	return in, out, nil
}

// parseStatm reads the resident set size in pages from /proc/<pid>/statm.
func parseStatm(r io.Reader) (uint64, error) {
	data, err := io.ReadAll(io.LimitReader(r, 256))
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(string(data))
	if len(fields) < 2 {
		return 0, fmt.Errorf("unexpected statm: %q", string(data))
	}
	return strconv.ParseUint(fields[1], 10, 64)
}

// buildHostSample turns the current readings plus the previous snapshot into a
// sample with rates instead of raw counters.
func buildHostSample(now time.Time, prev procSnapshot, cpu cpuTimes, swapIn, swapOut, rssPages uint64, load1 float64, gc runtime.MemStats, fds int, sched schedSnapshot, procTicks, volCtxSw, involCtxSw, nrThrottled, throttledUS uint64) HostSample {
	sample := HostSample{
		TS:          now,
		Load1:       load1,
		RSSBytes:    rssPages * uint64(os.Getpagesize()),
		Goroutines:  runtime.NumGoroutine(),
		NumGC:       gc.NumGC,
		FDs:         fds,
		UptimeS:     now.Sub(prev.startedAt).Seconds(),
		SwapInPage:  swapIn,
		SwapOutPage: swapOut,
	}

	if prev.sampled && now.After(prev.sampledAt) && procTicks >= prev.procTicks {
		elapsed := now.Sub(prev.sampledAt).Seconds()
		if elapsed > 0 {
			sample.ProcessCPUPct = float64(procTicks-prev.procTicks) / 100.0 / elapsed * 100
		}
	}

	if schedDelta := schedulerDelta(prev.sched, sched); schedDelta.samples > 0 {
		sample.SchedSamples = schedDelta.samples
		sample.SchedP99MS = schedDelta.p99ms
		sample.SchedMaxMS = schedDelta.maxms
	}

	if prev.sampled {
		elapsed := now.Sub(prev.sampledAt).Seconds()
		if elapsed > 0 {
			totalDelta := float64(cpu.total - prev.cpu.total)
			if totalDelta > 0 {
				sample.CPUBusyPct = float64(cpu.busy-prev.cpu.busy) / totalDelta * 100
				sample.IOWaitPct = float64(cpu.iowait-prev.cpu.iowait) / totalDelta * 100
				sample.StealPct = float64(cpu.steal-prev.cpu.steal) / totalDelta * 100
			}
		}
		if swapIn > prev.swapIn {
			sample.SwapInPage = swapIn - prev.swapIn
		} else {
			sample.SwapInPage = 0
		}
		if swapOut > prev.swapOut {
			sample.SwapOutPage = swapOut - prev.swapOut
		} else {
			sample.SwapOutPage = 0
		}
		if gc.NumGC > prev.gcCount {
			cycles := uint64(gc.NumGC - prev.gcCount)
			pauseDelta := gc.PauseTotalNs - prev.gcPause
			sample.GCPauseMS = float64(pauseDelta) / float64(cycles) / 1e6
		}
		if volCtxSw >= prev.volCtxSw {
			sample.VoluntaryCtxSw = volCtxSw - prev.volCtxSw
		}
		if involCtxSw >= prev.involCtxSw {
			sample.InvoluntaryCtxSw = involCtxSw - prev.involCtxSw
		}
		if nrThrottled >= prev.cgThrottled {
			sample.CgroupNrThrottled = nrThrottled - prev.cgThrottled
		}
		sample.CgroupThrottledUS = throttledUS
	} else {
		// First sample: no deltas yet, only absolute counters.
		sample.SwapInPage = swapIn
		sample.SwapOutPage = swapOut
		sample.VoluntaryCtxSw = volCtxSw
		sample.InvoluntaryCtxSw = involCtxSw
	}

	return sample
}

func readCPU() (cpuTimes, error) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return cpuTimes{}, err
	}
	defer f.Close()
	return parseProcStat(f)
}

func readLoad1() (float64, error) {
	f, err := os.Open("/proc/loadavg")
	if err != nil {
		return 0, err
	}
	defer f.Close()
	return parseLoadavg(f)
}

func readSwap() (uint64, uint64, error) {
	f, err := os.Open("/proc/vmstat")
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	return parseVmstat(f)
}

func readRSSPages() (uint64, error) {
	f, err := os.Open("/proc/self/statm")
	if err != nil {
		return 0, err
	}
	defer f.Close()
	return parseStatm(f)
}

func readFDCount() int {
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return 0
	}
	return len(entries)
}

// ctxSwitches reads voluntary and involuntary context switch counts from
// /proc/self/status. These are absolute counters; the caller diffs them.
func readCtxSwitches() (voluntary, involuntary uint64) {
	f, err := os.Open("/proc/self/status")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "voluntary_ctxt_switches:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				voluntary, _ = strconv.ParseUint(fields[1], 10, 64)
			}
		} else if strings.HasPrefix(line, "nonvoluntary_ctxt_switches:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				involuntary, _ = strconv.ParseUint(fields[1], 10, 64)
			}
		}
	}
	return voluntary, involuntary
}

// readCgroupThrottle reads nr_throttled and throttled_usec from
// /sys/fs/cgroup/cpu.stat (cgroup v2). Returns zeros when not available
// (non-container or cgroup v1 host).
func readCgroupThrottle() (nrThrottled, throttledUS uint64) {
	f, err := os.Open("/sys/fs/cgroup/cpu.stat")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 2 {
			continue
		}
		switch fields[0] {
		case "nr_throttled":
			nrThrottled, _ = strconv.ParseUint(fields[1], 10, 64)
		case "throttled_usec":
			throttledUS, _ = strconv.ParseUint(fields[1], 10, 64)
		}
	}
	return nrThrottled, throttledUS
}

// StartHostSampler begins sampling the host every interval until Stop is
// called. It is a no-op when already started.
func (c *Collector) StartHostSampler(interval time.Duration) {
	if interval <= 0 {
		interval = 10 * time.Second
	}

	c.mu.Lock()
	if c.started {
		c.mu.Unlock()
		return
	}
	c.started = true
	c.mu.Unlock()

	c.sampleHost()

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-c.stopCh:
				return
			case <-ticker.C:
				c.sampleHost()
			}
		}
	}()
}

// Stop terminates the host sampler.
func (c *Collector) Stop() {
	c.mu.Lock()
	started := c.started
	c.started = false
	c.mu.Unlock()
	if !started {
		return
	}
	select {
	case <-c.stopCh:
	default:
		close(c.stopCh)
	}
}

// HostSamples returns the retained host samples, oldest first.
func (c *Collector) HostSamples() []HostSample {
	c.hostMu.RLock()
	defer c.hostMu.RUnlock()

	count := c.hostNext
	if c.hostFilled {
		count = c.hostCap
	}
	out := make([]HostSample, 0, count)
	for i := 0; i < count; i++ {
		idx := c.hostNext - count + i
		if idx < 0 {
			idx += c.hostCap
		}
		out = append(out, c.host[idx])
	}
	return out
}

// LatestHostSample returns the most recent sample, if any.
func (c *Collector) LatestHostSample() (HostSample, bool) {
	c.hostMu.RLock()
	defer c.hostMu.RUnlock()

	if !c.hostFilled && c.hostNext == 0 {
		return HostSample{}, false
	}
	idx := c.hostNext - 1
	if idx < 0 {
		idx = c.hostCap - 1
	}
	return c.host[idx], true
}

var (
	procStartTime   = time.Now()
	samplerSnapshot = procSnapshot{}
	samplerMu       sync.Mutex
)

// sampleHost reads the host and process counters once and stores the result.
func (c *Collector) sampleHost() {
	samplerMu.Lock()
	prev := samplerSnapshot
	samplerMu.Unlock()

	now := time.Now()
	cpu, err := readCPU()
	if err != nil {
		return
	}
	load1, _ := readLoad1()
	swapIn, swapOut, _ := readSwap()
	rssPages, _ := readRSSPages()

	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	if !prev.sampled {
		prev.startedAt = procStartTime
	}

	currentSched := readSchedLatency()
	procTicks := readSelfCPUTicks()
	volCtxSw, involCtxSw := readCtxSwitches()
	nrThrottled, throttledUS := readCgroupThrottle()

	sample := buildHostSample(now, prev, cpu, swapIn, swapOut, rssPages, load1, mem, readFDCount(), currentSched, procTicks, volCtxSw, involCtxSw, nrThrottled, throttledUS)
	sample.sched = currentSched

	samplerMu.Lock()
	samplerSnapshot = procSnapshot{
		cpu:         cpu,
		swapIn:      swapIn,
		swapOut:     swapOut,
		gcCount:     mem.NumGC,
		gcPause:     mem.PauseTotalNs,
		procTicks:   procTicks,
		volCtxSw:    volCtxSw,
		involCtxSw:  involCtxSw,
		cgThrottled: nrThrottled,
		sampled:     true,
		sampledAt:   now,
		startedAt:   prev.startedAt,
		sched:       sample.sched,
	}
	samplerMu.Unlock()

	c.hostMu.Lock()
	c.host[c.hostNext] = sample
	c.hostNext++
	if c.hostNext >= c.hostCap {
		c.hostNext = 0
		c.hostFilled = true
	}
	c.hostMu.Unlock()

	c.RecordPoolSnapshot()
	c.queueHostSample(sample)
}

func sortStageSummaries(stats []StageSummary) {
	sort.Slice(stats, func(i, j int) bool {
		if stats[i].P95US != stats[j].P95US {
			return stats[i].P95US > stats[j].P95US
		}
		return stats[i].Stage < stats[j].Stage
	})
}
