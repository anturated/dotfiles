package main

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"text/template"
)

// the generated flake: small, uses mine as an input. see TODDLER.md.

const flakeTmpl = `{
  description = "{{.Hostname}}, a Ceirios machine";

  inputs.ceirios.url = "{{.Input}}";

  outputs =
    { ceirios, ... }:
    {
      nixosConfigurations."{{.Hostname}}" = ceirios.lib.mkHost "{{.Hostname}}" {
        path = ./machines/{{.Hostname}};
        modules = [ ./users ];
      };
    };
}
`

const usersTmpl = `{
  imports = [
{{- range .}}
    ./{{.}}.nix
{{- end}}
  ];
}
`

const userTmpl = `{
  ceirios.allUsers.{{.Username}} = {
    hashedPassword = "{{.PasswordHash}}";
  };
}
`

// the rebuild half of my justfile. note: not a template, just uses {{ }} too
const justfile = `flake := justfile_directory()

[private]
[no-exit-message]
builder action *args:
  #!/usr/bin/env bash
  set -euo pipefail
  nixos-rebuild {{ action }} \
    --flake {{ flake }} \
    --log-format internal-json \
    --no-reexec \
    --sudo \
    {{ args }} \
    |& nom --json

alias rb := rebuild

# rebuild and switch
[no-exit-message]
rebuild *args: (builder "switch" args)

# rebuild, switch on reboot
[no-exit-message]
boot *args: (builder "boot" args)

# switch without making it the boot default
[no-exit-message]
test *args: (builder "test" args)

# update ceirios (and nixpkgs with it), doesn't rebuild
[no-exit-message]
update *inputs:
  nix flake update {{ inputs }} --flake {{ flake }}
`

const machineTmpl = `{ ... }:

{
  imports = [ ./hardware.nix ];

  ceirios = {
    profiles = {
{{- range .Profiles}}
      {{.}}.enable = true;
{{- end}}
    };

    hardware = {
{{- if .CPU}}
      cpu = "{{.CPU}}";
{{- end}}
{{- if .GPU}}
      gpu = "{{.GPU}}";
{{- end}}
{{- if .BusPrimary}}

      busIds = {
        primary = "{{.BusPrimary}}";
        discrete = "{{.BusDiscrete}}";
      };
{{- end}}
{{- if .Monitors}}

      monitors = {
{{- range .Monitors}}
        {{.Name}} = {
          width = {{.Width}};
          height = {{.Height}};
          refresh-rate = {{.Refresh}};
{{- if .X}}
          x = {{.X}};
{{- end}}
{{- if ne .Scale 1.0}}
          scale = {{nixFloat .Scale}};
{{- end}}
        };
{{- end}}
      };
{{- end}}
{{- if .Keyboard}}

      keyboard.layouts = "{{.Keyboard}}";
{{- end}}
    };
{{- if .Network}}

    networking = {
      interface = "{{.Network.Interface}}";
      ip = "{{.Network.IP}}";
      prefix = {{.Network.Prefix}};
      gateway = "{{.Network.Gateway}}";
    };
{{- end}}

    users.{{.User}} = {
      home = "desant";
    };
{{- if .Grub}}

    boot = {
      loader = "grub";
      grub.device = "{{.Grub}}";
    };
{{- else}}

    # generated machines show the boot menu so rollbacks are findable
    boot.timeout = 3;
{{- end}}

    system = {
      stateVersion = "{{.Release}}";
{{- if .TimeZone}}
      timeZone = "{{.TimeZone}}";
{{- end}}
      flakeDir = "/home/{{.User}}/dev/dotfiles";
{{- if .Binaries}}

      # appimages and downloaded binaries
      security.binaries.enable = true;
{{- end}}
    };
  };
{{- if .Grub}}

  # note: bios only, the ceirios grub module assumes efi otherwise
  boot.loader = {
    grub.efiSupport = false;
    grub.configurationLimit = 10;
    efi.canTouchEfiVariables = false;
  };
{{- else}}

  boot.loader.systemd-boot.configurationLimit = 10;
{{- end}}
{{- if .Swap}}

  swapDevices = [ { device = "/swap/swapfile"; } ];
{{- end}}

  # note: nixos-generate-config only picks up subvol=, the rest goes here
  fileSystems = {
    "/".options = [
      "compress=zstd"
      "noatime"
    ];
    "/nix".options = [
      "compress=zstd"
      "noatime"
    ];
{{- if not .OwnHome}}
    "/home".options = [
      "compress=zstd"
      "noatime"
    ];
{{- end}}
  };
}
`

type machineData struct {
	Hardware
	Profiles []string
	Keyboard string
	TimeZone string
	Network  *StaticNet
	User     string
	Grub     string
	Release  string
	Swap     bool
	OwnHome  bool
	Binaries bool
}

var tmplFuncs = template.FuncMap{
	"nixFloat": func(f float64) string {
		s := strconv.FormatFloat(f, 'f', -1, 64)
		if !strings.Contains(s, ".") {
			s += ".0"
		}
		return s
	},
}

func render(a *Answers, release string) (map[string]string, error) {
	d := machineData{
		Hardware: a.Hardware,
		Profiles: a.Profiles.names(),
		Binaries: a.Profiles.Binaries,
		Keyboard: a.Keyboard,
		TimeZone: a.TimeZone,
		Network:  a.Network,
		User:     a.owner(),
		Release:  release,
		Swap:     a.Disk.SwapGiB > 0,
		OwnHome:  a.Disk.Mode == "manual" && a.Disk.Home.Action != "none",
	}

	// servers are headless, no point
	if a.Kind == kindServer {
		d.Monitors = nil
	}
	// these are the defaults anyway
	if d.Keyboard == "us" {
		d.Keyboard = ""
	}

	if !a.Hardware.UEFI {
		d.Grub = stableDiskPath(a.Disk.Disk)
	}

	files := map[string]string{}
	add := func(path, tmpl string, data any) error {
		var buf bytes.Buffer
		t, err := template.New(path).Funcs(tmplFuncs).Parse(tmpl)
		if err != nil {
			return err
		}
		if err := t.Execute(&buf, data); err != nil {
			return fmt.Errorf("rendering %s: %w", path, err)
		}
		files[path] = buf.String()
		return nil
	}

	var users []string
	if a.Kind != kindServer {
		users = append(users, a.Username)
		if err := add("users/"+a.Username+".nix", userTmpl, a); err != nil {
			return nil, err
		}
	}

	if err := add("users/default.nix", usersTmpl, users); err != nil {
		return nil, err
	}
	if err := add("flake.nix", flakeTmpl, map[string]string{"Hostname": a.Hostname, "Input": flakeInput()}); err != nil {
		return nil, err
	}
	if err := add("machines/"+a.Hostname+"/default.nix", machineTmpl, d); err != nil {
		return nil, err
	}
	files["justfile"] = justfile

	return files, nil
}

func (p Profiles) names() []string {
	var on []string
	for _, x := range []struct {
		on   bool
		name string
	}{
		{p.Graphical, "graphical"},
		{p.Headless, "headless"},
		{p.Workstation, "workstation"},
		{p.Gaming, "gaming"},
		{p.Laptop, "laptop"},
		{p.Virtualisation, "virtualisation"},
		{p.QemuGuest, "qemuGuest"},
		{p.Server, "server"},
		{p.AppStore, "appStore"},
	} {
		if x.on {
			on = append(on, x.name)
		}
	}
	return on
}

// /dev/sda can turn into /dev/sdb, by-id doesn't
func stableDiskPath(disk string) string {
	ids, _ := filepath.Glob("/dev/disk/by-id/*")
	for _, id := range ids {
		if strings.Contains(filepath.Base(id), "-part") {
			continue
		}
		if target, err := filepath.EvalSymlinks(id); err == nil && target == disk {
			return id
		}
	}
	return disk
}
