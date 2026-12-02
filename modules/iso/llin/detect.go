package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type Hardware struct {
	UEFI        bool      `json:"uefi"`
	CPU         string    `json:"cpu"`  // ceirios.hardware.cpu, "" if unknown
	Virt        string    `json:"virt"` // systemd-detect-virt, "" on bare metal
	GPU         string    `json:"gpu"`  // ceirios.hardware.gpu, "" if unknown
	BusPrimary  string    `json:"bus_primary,omitempty"`
	BusDiscrete string    `json:"bus_discrete,omitempty"`
	Laptop      bool      `json:"laptop"`
	RAMGiB      int       `json:"ram_gib"`
	Monitors    []Monitor `json:"monitors"`
}

func detectHardware() Hardware {
	hw := Hardware{
		UEFI:   exists("/sys/firmware/efi"),
		Virt:   detectVirt(),
		Laptop: detectLaptop(),
		RAMGiB: detectRAM(),
	}

	hw.CPU = detectCPU()
	if hw.CPU != "" && hw.Virt != "" {
		hw.CPU += "-vm"
	}

	detectGPU(&hw)
	hw.Monitors = detectMonitors()

	logf("hardware: %+v", hw)
	return hw
}

func (hw Hardware) qemuGuest() bool {
	return hw.Virt == "kvm" || hw.Virt == "qemu"
}

func detectVirt() string {
	// exits non-zero on bare metal
	out, err := exec.Command("systemd-detect-virt").Output()
	v := strings.TrimSpace(string(out))
	if err != nil || v == "none" {
		return ""
	}
	return v
}

func detectCPU() string {
	f, err := os.Open("/proc/cpuinfo")
	if err != nil {
		return ""
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if !ok || strings.TrimSpace(k) != "vendor_id" {
			continue
		}
		switch strings.TrimSpace(v) {
		case "GenuineIntel":
			return "intel"
		case "AuthenticAMD":
			return "amd"
		}
		return ""
	}
	return ""
}

func detectLaptop() bool {
	// smbios chassis types: notebook, portable, laptop, sub notebook, tablet, convertible
	if b, err := os.ReadFile("/sys/class/dmi/id/chassis_type"); err == nil {
		switch strings.TrimSpace(string(b)) {
		case "8", "9", "10", "14", "30", "31", "32":
			return true
		}
	}

	bats, _ := filepath.Glob("/sys/class/power_supply/BAT*")
	return len(bats) > 0
}

func detectRAM() int {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var kb int
		if n, _ := fmt.Sscanf(sc.Text(), "MemTotal: %d kB", &kb); n == 1 {
			// firmware eats some, 14.9 GiB usable is a 16 GiB machine
			const twoGiB = 2 * 1024 * 1024
			return (kb + twoGiB - 1) / twoGiB * 2
		}
	}
	return 0
}

type gpuDev struct {
	vendor string
	bus    string
}

const (
	vendorNvidia = "0x10de"
	vendorAMD    = "0x1002"
	vendorIntel  = "0x8086"
)

func detectGPU(hw *Hardware) {
	devs, _ := filepath.Glob("/sys/bus/pci/devices/*")

	var gpus []gpuDev
	for _, d := range devs {
		class := readTrim(filepath.Join(d, "class"))
		// vga, 3d controller, display controller
		if !strings.HasPrefix(class, "0x0300") && !strings.HasPrefix(class, "0x0302") && !strings.HasPrefix(class, "0x0380") {
			continue
		}
		gpus = append(gpus, gpuDev{
			vendor: readTrim(filepath.Join(d, "vendor")),
			bus:    busID(filepath.Base(d)),
		})
	}

	var nvidia, amd, intel *gpuDev
	for i := range gpus {
		switch gpus[i].vendor {
		case vendorNvidia:
			nvidia = &gpus[i]
		case vendorAMD:
			amd = &gpus[i]
		case vendorIntel:
			intel = &gpus[i]
		}
	}

	igpu := intel
	if igpu == nil {
		igpu = amd
	}

	switch {
	// desktops plug monitors into the nvidia card, hybrid only makes sense on laptops
	case nvidia != nil && igpu != nil && hw.Laptop:
		hw.GPU = "nv-hybrid"
		hw.BusPrimary = igpu.bus
		hw.BusDiscrete = nvidia.bus
	case nvidia != nil:
		hw.GPU = "nvidia"
	case amd != nil:
		hw.GPU = "amd"
	case intel != nil:
		hw.GPU = "intel"
	}
}

// 0000:0a:00.0 → 10:0:0. sysfs is hex, prime wants decimal.
func busID(addr string) string {
	parts := strings.Split(addr, ":")
	if len(parts) != 3 {
		return ""
	}
	devFn := strings.Split(parts[2], ".")
	if len(devFn) != 2 {
		return ""
	}

	bus, err1 := strconv.ParseInt(parts[1], 16, 64)
	dev, err2 := strconv.ParseInt(devFn[0], 16, 64)
	fn, err3 := strconv.ParseInt(devFn[1], 16, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return ""
	}
	return fmt.Sprintf("%d:%d:%d", bus, dev, fn)
}

func readTrim(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func (hw Hardware) describe() string {
	var parts []string

	switch {
	case strings.HasPrefix(hw.CPU, "amd"):
		parts = append(parts, "AMD CPU")
	case strings.HasPrefix(hw.CPU, "intel"):
		parts = append(parts, "Intel CPU")
	}

	switch hw.GPU {
	case "nv-hybrid":
		parts = append(parts, "NVIDIA + integrated GPU")
	case "nvidia":
		parts = append(parts, "NVIDIA GPU")
	case "amd":
		parts = append(parts, "AMD GPU")
	case "intel":
		parts = append(parts, "Intel GPU")
	}

	if hw.Laptop {
		parts = append(parts, "laptop")
	}
	if hw.Virt != "" {
		parts = append(parts, "virtual machine ("+hw.Virt+")")
	}
	parts = append(parts, fmt.Sprintf("%d GiB RAM", hw.RAMGiB))

	if hw.UEFI {
		parts = append(parts, "UEFI")
	} else {
		parts = append(parts, "BIOS")
	}

	return strings.Join(parts, " · ")
}
