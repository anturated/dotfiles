package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type Monitor struct {
	Name     string  `json:"name"` // drm connector, same as hyprland's
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	Refresh  int     `json:"refresh"`
	WidthMM  int     `json:"width_mm"`
	HeightMM int     `json:"height_mm"`
	Internal bool    `json:"internal"`
	Scale    float64 `json:"scale"`
	X        int     `json:"x"`
}

func detectMonitors() []Monitor {
	conns, _ := filepath.Glob("/sys/class/drm/card*-*")

	var mons []Monitor
	for _, c := range conns {
		if readTrim(filepath.Join(c, "status")) != "connected" {
			continue
		}
		edid, err := os.ReadFile(filepath.Join(c, "edid"))
		if err != nil {
			continue
		}

		m, ok := parseEDID(edid)
		if !ok {
			continue
		}

		// card1-eDP-1 → eDP-1
		_, m.Name, _ = strings.Cut(filepath.Base(c), "-")
		m.Internal = strings.HasPrefix(m.Name, "eDP") || strings.HasPrefix(m.Name, "LVDS") || strings.HasPrefix(m.Name, "DSI")
		m.Scale = pickScale(m)
		mons = append(mons, m)
	}

	// laptop panel first (main), then left to right by name. real positions are a guess anyway.
	sort.SliceStable(mons, func(i, j int) bool {
		if mons[i].Internal != mons[j].Internal {
			return mons[i].Internal
		}
		return mons[i].Name < mons[j].Name
	})

	x := 0
	for i := range mons {
		mons[i].X = x
		x += int(float64(mons[i].Width) / mons[i].Scale)
	}

	return mons
}

type timing struct {
	w, h, refresh, wmm, hmm int
}

func parseEDID(b []byte) (Monitor, bool) {
	header := []byte{0x00, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x00}
	if len(b) < 128 || string(b[:8]) != string(header) {
		return Monitor{}, false
	}

	var timings []timing
	for off := 54; off+18 <= 126; off += 18 {
		if t, ok := parseDTD(b[off : off+18]); ok {
			timings = append(timings, t)
		}
	}
	if len(timings) == 0 {
		return Monitor{}, false
	}
	preferred := timings[0]

	// high refresh modes usually hide in the cta extension blocks.
	// note: some live in displayid blocks instead, those aren't parsed, you get the base mode
	for i := 1; i <= int(b[126]) && len(b) >= 128*(i+1); i++ {
		ext := b[128*i : 128*(i+1)]
		if ext[0] != 0x02 || ext[2] == 0 {
			continue
		}
		for off := int(ext[2]); off+18 <= 127; off += 18 {
			if t, ok := parseDTD(ext[off : off+18]); ok {
				timings = append(timings, t)
			}
		}
	}

	best := preferred
	for _, t := range timings {
		if t.w == preferred.w && t.h == preferred.h && t.refresh > best.refresh {
			best.refresh = t.refresh
		}
	}

	m := Monitor{
		Width:    best.w,
		Height:   best.h,
		Refresh:  best.refresh,
		WidthMM:  preferred.wmm,
		HeightMM: preferred.hmm,
	}

	// fall back to the (cm) screen size in the base block
	if m.WidthMM == 0 {
		m.WidthMM, m.HeightMM = int(b[21])*10, int(b[22])*10
	}

	return m, true
}

// detailed timing descriptor, 18 bytes
func parseDTD(d []byte) (timing, bool) {
	clock := int(d[0]) | int(d[1])<<8 // 10 kHz units, 0 = not a timing
	if clock == 0 {
		return timing{}, false
	}

	w := int(d[2]) | int(d[4]&0xf0)<<4
	hblank := int(d[3]) | int(d[4]&0x0f)<<8
	h := int(d[5]) | int(d[7]&0xf0)<<4
	vblank := int(d[6]) | int(d[7]&0x0f)<<8
	if w == 0 || h == 0 {
		return timing{}, false
	}

	refresh := math.Round(float64(clock) * 10000 / float64((w+hblank)*(h+vblank)))

	return timing{
		w:       w,
		h:       h,
		refresh: int(refresh),
		wmm:     int(d[12]) | int(d[14]&0xf0)<<4,
		hmm:     int(d[13]) | int(d[14]&0x0f)<<8,
	}, true
}

// dpi divided by a comfortable dpi, snapped to 0.25.
// laptop panels sit closer to your face so they get a higher target.
func pickScale(m Monitor) float64 {
	// tvs and projectors like to report nonsense sizes (or the aspect ratio in cm)
	if m.WidthMM < 100 {
		return 1
	}

	dpi := float64(m.Width) / (float64(m.WidthMM) / 25.4)
	target := 110.0
	if m.Internal {
		target = 130
	}
	raw := dpi / target

	// hyprland refuses scales that don't divide the resolution into whole pixels
	best := 1.0
	for s := 1.0; s <= 3.0; s += 0.25 {
		if cleanScale(m.Width, m.Height, s) && math.Abs(s-raw) < math.Abs(best-raw) {
			best = s
		}
	}
	return best
}

func cleanScale(w, h int, s float64) bool {
	whole := func(x float64) bool { return math.Abs(x-math.Round(x)) < 0.001 }
	return whole(float64(w)/s) && whole(float64(h)/s)
}

func (m Monitor) describe() string {
	s := fmt.Sprintf("%s %dx%d@%d", m.Name, m.Width, m.Height, m.Refresh)
	if m.Scale != 1 {
		s += fmt.Sprintf(" ×%g", m.Scale)
	}
	return s
}
