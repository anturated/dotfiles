package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/huh"
)

// static ip settings, if we had to set them up by hand. servers reuse these.
type StaticNet struct {
	Interface string `json:"interface"`
	IP        string `json:"ip"`
	Prefix    int    `json:"prefix"`
	Gateway   string `json:"gateway"`
}

var staticNet *StaticNet

// http instead of ping, some networks drop icmp
func online() error {
	c := http.Client{Timeout: 8 * time.Second}
	resp, err := c.Head("https://cache.nixos.org/nix-cache-info")
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func ensureNetwork(interactive bool) error {
	say("Checking if we have internet...")

	for {
		err := online()
		if err == nil {
			say("You have internet.")
			return nil
		}
		logf("connectivity check: %v", err)

		if !interactive {
			return fmt.Errorf("no internet: %w", err)
		}

		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) && hasDefaultRoute() {
			say("We're connected, but website names don't resolve (DNS).")
			if err := askNameserver(); err != nil {
				return err
			}
			continue
		}

		say("No internet.")

		opts := []huh.Option[string]{}
		if hasWifi() {
			opts = append(opts, huh.NewOption("Connect to Wi-Fi", "wifi"))
		}
		opts = append(opts,
			huh.NewOption("Try again (plugged in a cable?)", "retry"),
			huh.NewOption("Advanced: static IP (VPS without DHCP)", "static"),
		)

		choice, err := choose("How do we get online?", "", opts...)
		if err != nil {
			return err
		}

		switch choice {
		case "wifi":
			err = connectWifi()
		case "static":
			err = setupStatic()
		}
		if err != nil {
			if errors.Is(err, huh.ErrUserAborted) {
				return err
			}
			warn("%v", err)
		}
	}
}

func hasDefaultRoute() bool {
	out, err := output("ip", "route", "show", "default")
	return err == nil && out != ""
}

func hasWifi() bool {
	out, err := output("nmcli", "-t", "-f", "TYPE", "device")
	return err == nil && strings.Contains(out, "wifi")
}

type wifiNet struct {
	ssid     string
	signal   int
	security string
}

func connectWifi() error {
	say("Looking for networks...")
	out, err := output("nmcli", "-t", "-f", "SSID,SIGNAL,SECURITY", "device", "wifi", "list", "--rescan", "yes")
	if err != nil {
		return err
	}

	// keep the strongest signal per network name
	best := map[string]wifiNet{}
	for _, line := range strings.Split(out, "\n") {
		f := splitNmcli(line)
		if len(f) < 3 || f[0] == "" {
			continue
		}
		signal, _ := strconv.Atoi(f[1])
		if cur, ok := best[f[0]]; !ok || signal > cur.signal {
			best[f[0]] = wifiNet{ssid: f[0], signal: signal, security: f[2]}
		}
	}
	if len(best) == 0 {
		return errors.New("no Wi-Fi networks found")
	}

	nets := make([]wifiNet, 0, len(best))
	for _, n := range best {
		nets = append(nets, n)
	}
	sort.Slice(nets, func(i, j int) bool { return nets[i].signal > nets[j].signal })

	opts := make([]huh.Option[wifiNet], 0, len(nets))
	for _, n := range nets {
		lock := ""
		if n.security != "" && n.security != "--" {
			lock = " (locked)"
		}
		opts = append(opts, huh.NewOption(fmt.Sprintf("%-32s %3d%%%s", n.ssid, n.signal, lock), n))
	}

	var picked wifiNet
	if err := fields(huh.NewSelect[wifiNet]().
		Title("Pick your Wi-Fi").
		Options(opts...).
		Height(12).
		Value(&picked)); err != nil {
		return err
	}

	args := []string{"device", "wifi", "connect", picked.ssid}
	if picked.security != "" && picked.security != "--" {
		var pw string
		if err := fields(huh.NewInput().
			Title("Wi-Fi password").
			EchoMode(huh.EchoModePassword).
			Value(&pw)); err != nil {
			return err
		}
		args = append(args, "password", pw)
	}

	say("Connecting to %s...", picked.ssid)
	return cmd{name: "nmcli", args: args, secret: true}.exec(nil)
}

// nmcli -t separates fields with ':' and escapes literal ones as '\:'
func splitNmcli(line string) []string {
	var fields []string
	var cur strings.Builder
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\' && i+1 < len(line):
			i++
			cur.WriteByte(line[i])
		case line[i] == ':':
			fields = append(fields, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(line[i])
		}
	}
	return append(fields, cur.String())
}

func adapters() []string {
	entries, err := os.ReadDir("/sys/class/net")
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.Name() != "lo" {
			names = append(names, e.Name())
		}
	}
	return names
}

func setupStatic() error {
	ifs := adapters()
	if len(ifs) == 0 {
		return errors.New("no network adapters found")
	}

	s := StaticNet{Interface: ifs[0]}
	if len(ifs) > 1 {
		opts := make([]huh.Option[string], 0, len(ifs))
		for _, i := range ifs {
			opts = append(opts, huh.NewOption(i, i))
		}
		var err error
		if s.Interface, err = choose("Choose the real adapter", "", opts...); err != nil {
			return err
		}
	}
	say("Your adapter is %s. Go to your provider's panel and find this info:", s.Interface)

	var ipIn, maskIn string
	if err := form(
		huh.NewGroup(
			huh.NewInput().
				Title("IPv4 address, optionally with /prefix").
				Placeholder("123.45.67.89/24").
				Validate(validIPOrCIDR).
				Value(&ipIn),
		),
		huh.NewGroup(
			huh.NewInput().
				Title("No prefix. Enter your netmask").
				Placeholder("255.255.255.0").
				Validate(validNetmask).
				Value(&maskIn),
		).WithHideFunc(func() bool { return strings.Contains(ipIn, "/") }),
		huh.NewGroup(
			huh.NewInput().
				Title("Gateway").
				Placeholder("172.31.1.1").
				Validate(validIP).
				Value(&s.Gateway),
		),
	); err != nil {
		return err
	}

	if ip, n, err := net.ParseCIDR(ipIn); err == nil {
		s.IP = ip.String()
		s.Prefix, _ = n.Mask.Size()
	} else {
		s.IP = ipIn
		s.Prefix, _ = net.IPMask(net.ParseIP(maskIn).To4()).Size()
	}
	cidr := fmt.Sprintf("%s/%d", s.IP, s.Prefix)

	// networkmanager would happily undo all of this
	_ = run("nmcli", "device", "set", s.Interface, "managed", "no")

	// link first, routes only work on an up link.
	// the gateway route is for providers that hand out a /32 with a gateway outside of it
	steps := [][]string{
		{"link", "set", s.Interface, "up"},
		{"addr", "flush", "dev", s.Interface},
		{"addr", "add", cidr, "dev", s.Interface},
		{"route", "replace", s.Gateway, "dev", s.Interface},
		{"route", "replace", "default", "via", s.Gateway, "dev", s.Interface, "onlink"},
	}
	for _, args := range steps {
		if err := run("ip", args...); err != nil {
			return err
		}
	}

	staticNet = &s
	return nil
}

func askNameserver() error {
	var ns string
	if err := fields(huh.NewInput().
		Title("Enter a nameserver (one is enough)").
		Description("Your provider's panel usually lists one. 1.1.1.1 works too.").
		Placeholder("1.1.1.1").
		Validate(validIP).
		Value(&ns)); err != nil {
		return err
	}

	f, err := os.OpenFile("/etc/resolv.conf", os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "nameserver %s\n", ns)
	return err
}

func validIP(s string) error {
	if net.ParseIP(s).To4() == nil {
		return errors.New("that's not an IPv4 address")
	}
	return nil
}

func validIPOrCIDR(s string) error {
	if _, _, err := net.ParseCIDR(s); err == nil {
		return nil
	}
	return validIP(s)
}

func validNetmask(s string) error {
	ip := net.ParseIP(s).To4()
	if ip == nil {
		return errors.New("that's not a netmask")
	}
	if ones, bits := net.IPMask(ip).Size(); ones == 0 && bits == 0 {
		return errors.New("that's not a valid netmask")
	}
	return nil
}
