{ pkgs, lib, config, inputs, ... }:

{
  # https://devenv.sh/packages/
  packages = [
    pkgs.git
    pkgs.gopls
    pkgs.claude-code
    # Needed to build the user interface.
    pkgs.pkg-config
    pkgs.wayland
    pkgs.libxkbcommon
    pkgs.libGL
  ];

  # Wayland only; see tags in package.nix.
  env.GOFLAGS = "-tags=nox11,novulkan";
  env.LD_LIBRARY_PATH = lib.makeLibraryPath [ pkgs.libGL ];

  # https://devenv.sh/languages/
  languages.go.enable = true;
}
