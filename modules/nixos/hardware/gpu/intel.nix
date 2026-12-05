# gonna trust isabelroses on this for now
{
  lib,
  pkgs,
  config,
  self,
  ...
}:

let
  inherit (lib.modules) mkIf;
  inherit (lib.lists) optionals;
  inherit (lib.strings) versionAtLeast;
  inherit (lib.attrsets) attrValues;
  inherit (config.ceirios.hardware) cpu gpu busIds;
  inherit (config.boot.kernelPackages) kernel;

  isHybrid = gpu == "nv-hybrid";
  useIntel = gpu == "intel" || isHybrid && cpu == "intel";
  hasBusId = useIntel && busIds.primary != null;
  pciAddr = self.lib.pciAddr busIds.primary;
in
{
  config = mkIf useIntel {
    # we enable modesetting since this is recomeneded for intel gpus
    services.xserver.videoDrivers = [ "modesetting" ];

    # force the iGPU to load first.
    # xe is linux 6.8+ and lunar lake+.
    # i915 and xe never claim the same gpu by default, so we can just load both.
    boot.initrd.kernelModules = mkIf isHybrid (
      [ "i915" ] ++ optionals (versionAtLeast kernel.version "6.8") [ "xe" ]
    );

    # if we have a "Broadwell" or later gpu
    # we only bother installing the media driver
    # don't know what that means but aight
    hardware.graphics = {
      extraPackages = attrValues {
        inherit (pkgs) intel-media-driver intel-compute-runtime vpl-gpu-rt;
      };

      extraPackages32 = attrValues {
        inherit (pkgs.pkgsi686Linux) intel-media-driver;
      };
    };

    # pin gpu to a specific path
    services.udev.extraRules = lib.mkIf hasBusId ''
      KERNEL=="card*", \
      KERNELS=="${pciAddr}", \
      SUBSYSTEM=="drm", \
      SUBSYSTEMS=="pci", \
      SYMLINK+="dri/intel-gpu"
    '';

    # environment.variables = mkIf (config.hardware.graphics.enable && device.gpu != "hybrid-nv") {
    #   LIBVA_DRIVER_NAME = "iHD"; # prefer the modern backend
    #   VDPAU_DRIVER = "va_gl";
    # };
  };
}
