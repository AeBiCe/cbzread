{ lib, buildGoModule, pkg-config, wayland, libxkbcommon, libGL, patchelf, imagemagick
, withBubbles ? false # can enlarge speech bubbles; much larger
}:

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
      ./LICENSE
      ./THIRD_PARTY_LICENSES
      ./main.go
      ./parent.go
      ./reader.go
      ./picker.go
      ./downloads.go
      ./files.go
      ./server.go
      ./link.go
    ];
  };
  # After changing go.mod, set this to the hash that `nix build` reports.
  vendorHash = "sha256-Yqi5hTkpWAjI3b5FceecLHq69pfL5hToITOtG7sQiDQ=";

  # Wayland with OpenGL ES only.
  tags = [ "nox11" "novulkan" ] ++ lib.optional withBubbles "bubbles";
  ldflags = [ "-s" "-w" ];

  nativeBuildInputs = [ pkg-config patchelf imagemagick ];
  buildInputs = [ wayland libxkbcommon libGL ];

  postInstall = ''
    install -Dm644 cbzread.desktop -t $out/share/applications
    install -Dm644 LICENSE THIRD_PARTY_LICENSES -t $out/share/licenses/cbzread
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
    homepage = "https://github.com/AeBiCe/cbzread";
    license = lib.licenses.gpl3Plus;
    mainProgram = "cbzread";
    platforms = lib.platforms.linux;
  };
}
