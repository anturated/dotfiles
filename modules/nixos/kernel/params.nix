# <https://www.kernel.org/doc/html/latest/admin-guide/kernel-parameters.html>
# taken from https://github.com/isabelroses/dotfiles/blob/main/modules/nixos/kernel/params.nix
{ lib, config, ... }:
let
  inherit (lib.lists) optionals;
  inherit (lib.options) mkEnableOption;
  inherit (config.ceirios.profiles) virtualisation;
  inherit (config.ceirios.hardware) cpu;

  cfg = config.ceirios.system;
  bootCfg = config.ceirios.boot;
in
{
  options.ceirios = {
    boot.silent = mkEnableOption ''
      silent boot
      (hides kernel logs, you get a clean screen during boot)'';

    system.kernel.tweaks.enable =
      mkEnableOption "security and performance related kernel parameters"
      // {
        default = true;
      };
  };

  config.boot.kernelParams = [
    # make stack-based attacks on the kernel harder
    "randomize_kstack_offset=on"

    # controls the behavior of vsyscalls. this has been defaulted to none back in 2016 - break really old binaries for security
    "vsyscall=none"

    # reduce most of the exposure of a heap attack to a single cache
    "slab_nomerge"

    # Disable debugfs which exposes sensitive kernel data
    "debugfs=off"

    # Sometimes certain kernel exploits will cause what is called an "oops" which is a kernel panic
    # that is recoverable. This will make it unrecoverable, and therefore safe to those attacks
    "oops=panic"

    # note: these 2 are broken since 7.3, nixos doesn't support lockdown (nixpkgs#578910)

    # only allow signed modules
    # "module.sig_enforce=1"

    # blocks access to all kernel memory, even preventing administrators from being able to inspect and probe the kernel
    # "lockdown=confidentiality"

    # enable buddy allocator free poisoning
    "page_poison=on"

    # performance improvement for direct-mapped memory-side-cache utilization, reduces the predictability of page allocations
    "page_alloc.shuffle=1"

    # disable sysrq keys. sysrq is seful for debugging, but also insecure
    "sysrq_always_enabled=0" # 0 | 1 # 0 means disabled

    # ignore access time (atime) updates on files, except when they coincide with updates to the ctime or mtime
    "rootflags=noatime"

    # linux security modules
    "lsm=landlock,lockdown,yama,integrity,apparmor,bpf,tomoyo,selinux"
  ]
  ++ optionals cfg.kernel.tweaks.enable [
    # https://en.wikipedia.org/wiki/Kernel_page-table_isolation
    # auto means kernel will automatically decide the pti state
    "pti=auto" # on || off

    # disable usb autosuspend
    "usbcore.autosuspend=-1"

    # disables resume and restores original swap space
    "noresume"

    # allow systemd to set and save the backlight state
    "acpi_backlight=native"

    # prevent the kernel from blanking plymouth out of the fb
    "fbcon=nodefer"

    # disable boot logo
    "logo.nologo"

    # disable the cursor in vt to get a black screen during intermissions
    "vt.global_cursor_default=0"
  ]
  ++ optionals bootCfg.silent [
    # tell the kernel to not be verbose, the voices are too loud
    "quiet"

    # kernel log message level
    "loglevel=3" # 1: system is unusable | 3: error condition | 7: very verbose

    # udev log message level
    "udev.log_level=3"

    # lower the udev log level to show only errors or worse
    "rd.udev.log_level=3"

    # disable systemd status messages
    # rd prefix means systemd-udev will be used instead of initrd
    "systemd.show_status=auto"
    "rd.systemd.show_status=auto"
  ]
  ++ optionals virtualisation.enable [
    # enable IOMMU for devices used in passthrough and provide better host performance
    "iommu=pt"
  ]
  ++ optionals (cpu == "intel") [
    # disable the intel_idle (it stinks anyway) driver and use acpi_idle instead
    # on AMD this results in worse power efficiency when idle so do it for intel only
    "idle=nomwait"
  ];
}
