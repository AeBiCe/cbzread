{ lib, buildGoModule, pkg-config, wayland, libxkbcommon, libGL, patchelf, imagemagick }:

buildGoModule {
  pname = "cbzread";
  version = "0.1.0";

  src = lib.fileset.toSource {
    root = ./.;
    fileset = lib.fileset.unions [
      ./go.mod
      ./go.sum
      ./internal
      ./logo.png
      ./cbzread.desktop
      ./main.go
      ./parent.go
      ./reader.go
      ./picker.go
      ./link.go
    ];
  };
  vendorHash = "sha256-FXagt3mBvDrADFqBl8nJDWFqBmNDZjNsSaino+uGtZE=";

  # Wayland with OpenGL ES only.
  tags = [ "nox11" "novulkan" ];
  ldflags = [ "-s" "-w" ];

  nativeBuildInputs = [ pkg-config patchelf imagemagick ];
  buildInputs = [ wayland libxkbcommon libGL ];

  postInstall = ''
    install -Dm644 cbzread.desktop -t $out/share/applications
    for size in 48 64 128 256 512; do
      icons=$out/share/icons/hicolor/''${size}x$size/apps
      mkdir -p $icons
      magick logo.png -resize ''${size}x$size -strip $icons/cbzread.png
    done
  '';

  # The OpenGL library is opened at run time, so the linker cannot see it.
  postFixup = ''
    patchelf --add-rpath ${lib.makeLibraryPath [ libGL ]} $out/bin/cbzread
  '';

  meta = {
    description = "Small, secure comic book reader for CBZ files";
    mainProgram = "cbzread";
    platforms = lib.platforms.linux;
  };
}
