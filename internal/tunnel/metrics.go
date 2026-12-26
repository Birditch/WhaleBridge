package tunnel

import (
	"fmt"
	"io"
	"runtime"
	"sort"
	"strings"
	"time"

	"whalebridge/internal/version"
)

// What whoever runs a relay needs to see at a glance, and what a monitoring
// system collects: how much is connected, how much is moving, how long things
// take and how much of the machine it costs. Sums and gauges only. Nothing
// here names an account, a device, a service or an address, and nothing is
// drawn from what streams carry.

var booted = time.Now()

// vitals is one reading of a relay.
type vitals struct {
	Version   string  `json:"version"`
	Since     any     `json:"since"`
	Uptime    float64 `json:"uptimeSeconds"`
	Platform  string  `json:"platform"`
	Go        string  `json:"go"`
	CPU       float64 `json:"cpuSeconds"` // processor time used since the start, 0 where it cannot be read
	Memory    uint64  `json:"memoryBytes"`
	Heap      uint64  `json:"heapBytes"`
	Routines  int     `json:"goroutines"`
	Files     int     `json:"openFiles"` // 0 where they cannot be counted
	FileLimit uint64  `json:"fileLimit"`

	Limit      int `json:"limit"`       // the most device slots this relay holds
	Slots      int `json:"slots"`       // device slots connected, idle or carrying
	Visitors   int `json:"visitors"`    // requests being served or waiting for a slot
	Waiting    int `json:"waiting"`     // of those, waiting for a slot
	Handshakes int `json:"handshaking"` // connections that have not shown a certificate yet
	Standby    int `json:"standby"`     // warm connections of access sides
	Direct     int `json:"direct"`      // connections between two computers it arranged and keeps: their data does not pass through it

	Routes  int   `json:"routes"`
	Online  int   `json:"routesOnline"` // routes whose device is connected
	Ready   int   `json:"routesReady"`  // of those, with a proven slot and a reachable target
	Active  int   `json:"streamsActive"`
	Streams int64 `json:"streamsTotal"`
	Up      int64 `json:"bytesUp"`
	Down    int64 `json:"bytesDown"`

	Accepted      int64   `json:"handshakesTotal"`
	Resumed       int64   `json:"handshakesResumed"`
	Reconnects    int64   `json:"reconnectsTotal"`
	Anomalies     int64   `json:"anomaliesTotal"` // events an operator should look at, see the event log
	Failovers     int64   `json:"failoversTotal"`
	QueueTimeouts int64   `json:"queueTimeoutsTotal"`
	Setups        int64   `json:"setupsTotal"`       // streams for which a device confirmed its target
	SetupSeconds  float64 `json:"setupSecondsTotal"` // the time those took from the request to the confirmation
	RTT           float64 `json:"rttSecondsMean"`    // round trip to the connected devices, 0 without one
	Devices       int     `json:"devices"`           // presence connections, of hub devices
}

// Vitals reads the relay as it is now.
func (s *Service) Vitals() vitals {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	cpu, files := consumption()
	v := vitals{Version: version.Current, Since: Stamp(booted), Uptime: time.Since(booted).Seconds(), Platform: runtime.GOOS + "/" + runtime.GOARCH,
		Go: runtime.Version(), CPU: cpu, Memory: m.Sys, Heap: m.HeapAlloc, Routines: runtime.NumGoroutine(), Files: files, FileLimit: descriptors()}
	g := s.Engine()
	if g == nil {
		return v
	}
	v.Limit, v.Slots, v.Visitors, v.Waiting = g.Limit, len(g.limit), len(g.visitors), len(g.waiting)
	v.Handshakes, v.Standby = len(g.handshakes), len(g.warmLimit)
	var rtt float64
	measured := 0
	for _, t := range g.Tunnels() {
		st := t.Snapshot()
		if t.Beacon {
			if st.Online {
				v.Devices++
			}
			continue
		}
		v.Routes++
		if st.Online {
			v.Online++
			if st.RTTms > 0 {
				rtt += st.RTTms / 1000
				measured++
			}
		}
		if st.Ready {
			v.Ready++
		}
		v.Active += st.Active
		v.Direct += st.Direct
		v.Streams += st.Streams
		v.Up += st.Up
		v.Down += st.Down
		v.Accepted += st.Handshakes
		v.Resumed += st.Resumed
		v.Reconnects += st.Reconnects
		v.Anomalies += st.Retries
		v.Failovers += st.Failovers
		v.QueueTimeouts += st.QueueTimeouts
		v.Setups += t.setups.Load()
		v.SetupSeconds += time.Duration(t.setupTime.Load()).Seconds()
	}
	if measured > 0 {
		v.RTT = rtt / float64(measured)
	}
	return v
}

// OperationalVitals is the relay's operational health and traffic summary
// without host OS, Go runtime, memory, CPU, or file-descriptor internals.
type OperationalVitals struct {
	Since         any     `json:"since"`
	Limit         int     `json:"limit"`
	Slots         int     `json:"slots"`
	Visitors      int     `json:"visitors"`
	Waiting       int     `json:"waiting"`
	Handshakes    int     `json:"handshaking"`
	Standby       int     `json:"standby"`
	Direct        int     `json:"direct"`
	Routes        int     `json:"routes"`
	Online        int     `json:"routesOnline"`
	Ready         int     `json:"routesReady"`
	Active        int     `json:"streamsActive"`
	Streams       int64   `json:"streamsTotal"`
	Up            int64   `json:"bytesUp"`
	Down          int64   `json:"bytesDown"`
	Accepted      int64   `json:"handshakesTotal"`
	Resumed       int64   `json:"handshakesResumed"`
	Reconnects    int64   `json:"reconnectsTotal"`
	Anomalies     int64   `json:"anomaliesTotal"`
	Failovers     int64   `json:"failoversTotal"`
	QueueTimeouts int64   `json:"queueTimeoutsTotal"`
	Setups        int64   `json:"setupsTotal"`
	SetupSeconds  float64 `json:"setupSecondsTotal"`
	RTT           float64 `json:"rttSecondsMean"`
	Devices       int     `json:"devices"`
}

// Operational strips host/process internals so web consoles show only relay
// capacity, traffic, and stability metrics.
func (v vitals) Operational() OperationalVitals {
	return OperationalVitals{
		Since: v.Since, Limit: v.Limit, Slots: v.Slots, Visitors: v.Visitors, Waiting: v.Waiting,
		Handshakes: v.Handshakes, Standby: v.Standby, Direct: v.Direct, Routes: v.Routes, Online: v.Online, Ready: v.Ready,
		Active: v.Active, Streams: v.Streams, Up: v.Up, Down: v.Down, Accepted: v.Accepted, Resumed: v.Resumed,
		Reconnects: v.Reconnects, Anomalies: v.Anomalies, Failovers: v.Failovers, QueueTimeouts: v.QueueTimeouts,
		Setups: v.Setups, SetupSeconds: v.SetupSeconds, RTT: v.RTT, Devices: v.Devices,
	}
}

// exposition renders a reading in the text format Prometheus collects.
func (v vitals) exposition(w io.Writer) {
	type sample struct {
		name, kind, help, labels string
		value                    float64
	}
	list := []sample{
		{"whalebridge_build_info", "gauge", "Version of the running program.", fmt.Sprintf(`version=%q`, v.Version), 1},
		{"whalebridge_uptime_seconds", "gauge", "Seconds since the process started.", "", v.Uptime},
		{"whalebridge_cpu_seconds_total", "counter", "Processor time used by the process.", "", v.CPU},
		{"whalebridge_memory_bytes", "gauge", "Memory obtained from the system.", "", float64(v.Memory)},
		{"whalebridge_heap_bytes", "gauge", "Memory in use on the heap.", "", float64(v.Heap)},
		{"whalebridge_goroutines", "gauge", "Goroutines running.", "", float64(v.Routines)},
		{"whalebridge_open_files", "gauge", "File descriptors open.", "", float64(v.Files)},
		{"whalebridge_file_limit", "gauge", "File descriptors the process may open.", "", float64(v.FileLimit)},
		{"whalebridge_slot_limit", "gauge", "Device slots the relay holds at most.", "", float64(v.Limit)},
		{"whalebridge_connections", "gauge", "Connections by what they are doing.", `kind="slot"`, float64(v.Slots)},
		{"whalebridge_connections", "", "", `kind="visitor"`, float64(v.Visitors)},
		{"whalebridge_connections", "", "", `kind="waiting"`, float64(v.Waiting)},
		{"whalebridge_connections", "", "", `kind="handshaking"`, float64(v.Handshakes)},
		{"whalebridge_connections", "", "", `kind="standby"`, float64(v.Standby)},
		{"whalebridge_devices_online", "gauge", "Hub devices with a presence connection.", "", float64(v.Devices)},
		{"whalebridge_direct_connections", "gauge", "Connections between two computers that the relay arranged and whose data does not pass through it.", "", float64(v.Direct)},
		{"whalebridge_routes", "gauge", "Routes the relay holds state for.", `state="known"`, float64(v.Routes)},
		{"whalebridge_routes", "", "", `state="online"`, float64(v.Online)},
		{"whalebridge_routes", "", "", `state="ready"`, float64(v.Ready)},
		{"whalebridge_streams_active", "gauge", "Streams being carried.", "", float64(v.Active)},
		{"whalebridge_streams_total", "counter", "Streams carried.", "", float64(v.Streams)},
		{"whalebridge_bytes_total", "counter", "Bytes carried, by direction.", `direction="up"`, float64(v.Up)},
		{"whalebridge_bytes_total", "", "", `direction="down"`, float64(v.Down)},
		{"whalebridge_handshakes_total", "counter", "Authenticated connections accepted.", "", float64(v.Accepted)},
		{"whalebridge_handshakes_resumed_total", "counter", "Of those, resumed TLS sessions.", "", float64(v.Resumed)},
		{"whalebridge_reconnects_total", "counter", "Times a device registered its presence anew.", "", float64(v.Reconnects)},
		{"whalebridge_anomalies_total", "counter", "Events worth an operator's attention.", "", float64(v.Anomalies)},
		{"whalebridge_failovers_total", "counter", "Requests moved to another slot before any data was sent.", "", float64(v.Failovers)},
		{"whalebridge_queue_timeouts_total", "counter", "Requests that found no slot in time.", "", float64(v.QueueTimeouts)},
		{"whalebridge_stream_setup_seconds_sum", "counter", "Time from a request to the device's confirmation, summed.", "", v.SetupSeconds},
		{"whalebridge_stream_setup_seconds_count", "counter", "Requests a device confirmed.", "", float64(v.Setups)},
		{"whalebridge_device_rtt_seconds", "gauge", "Mean round trip to the connected devices.", "", v.RTT},
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].name < list[j].name })
	var b strings.Builder
	last := ""
	for _, s := range list {
		if s.name != last {
			kind, help := s.kind, s.help
			for _, o := range list {
				if o.name == s.name && o.kind != "" {
					kind, help = o.kind, o.help
				}
			}
			fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s %s\n", s.name, help, s.name, kind)
			last = s.name
		}
		if s.labels != "" {
			fmt.Fprintf(&b, "%s{%s} %g\n", s.name, s.labels, s.value)
		} else {
			fmt.Fprintf(&b, "%s %g\n", s.name, s.value)
		}
	}
	_, _ = io.WriteString(w, b.String()) // a collector that left collects again
}
