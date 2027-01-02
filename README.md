<p align="center">
  <img src="packaging/logo.png" alt="" width="160">
</p>

<h1 align="center">cbzread</h1>

<p align="center">A small, fast and secure comic reader for Linux on Wayland.</p>

- **Your comics, anywhere.** Read CBZ files, or stream from Kavita, Komga, Codex
  and other OPDS servers, or download from them.
- **Pick up where you left off.** With Kavita and Codex, also on your other devices.
- **Your way of reading.** One page, two pages or webtoon, with Vim keys or the mouse.
- **Your colors.** Follows [tinty](https://github.com/tinted-theming/tinty), or uses
  any base16 or base24 scheme.
- **Safe with files you do not trust.** Comics are opened in a [sandbox](docs/SECURITY.md).
- **Speech bubbles, enlarged** one at a time. Optional and
  [experimental](docs/speech-bubbles.md).

## Try it

    nix run github:AeBiCe/cbzread -- ~/Comics

Or build it with `nix build`, or `go build -tags nox11,novulkan` in `nix develop`. More is in
[development](docs/development.md).

## Use it

    cbzread ~/Comics           # browse a folder
    cbzread "Some Comic.cbz"   # start reading

Or just start `cbzread`, and it asks for your folder or server. Press `F10` for what you
can do, `H` for the keys and `,` for the settings. If you prefer a file, all of it can
also be in `~/.config/cbzread/config.json`:

    {
      "folders": ["~/Comics"],
      "servers": [{"name": "Kavita", "url": "https://comics.example/api/opds/KEY"}]
    }

The address of a server has your key in it, so run `chmod 600` on that file.

More about [settings and themes](docs/settings.md), [keys](docs/keys.md) and
[servers](docs/servers.md). Ideas for later are in the [roadmap](docs/ROADMAP.md).

## License

<a href="LICENSE"><img src="docs/gplv3.png" alt="GPLv3 or later" align="right"></a>

cbzread is free software, under the [GNU GPL](LICENSE), version 3 or any later
version. It comes with no warranty. The libraries and the speech bubble model in it
have [licenses of their own](THIRD_PARTY_LICENSES).
