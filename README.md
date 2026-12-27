# cbzread

A small, native comic book reader for Wayland. It reads CBZ files, and streams
comics from servers such as Kavita without downloading them.

    cbzread ~/Comics              # browse a folder
    cbzread "Some Comic.cbz"      # open one comic

Without arguments it shows the folders listed in `~/.config/cbzread/config.json`:

    {"folders": ["~/Comics"]}

To show the thumbnails of unread pages sharp instead of blurred, add
`"blur_thumbnails": false`. To keep them blurred but show the one under the mouse
pointer sharp, add `"sharp_on_hover": true`.

## Servers

Any server works that has an OPDS catalog with page streaming (OPDS-PSE), such
as Kavita, Komga or Codex:

    {
      "folders": ["~/Comics"],
      "servers": [{"name": "Kavita", "url": "https://comics.example/api/opds/KEY"}]
    }

In Kavita the address is in your account settings. If a server wants a user name
and password instead of a key, as Komga does, put them in the address:
`https://user:password@comics.example/opds/v1.2/catalog`.

The address is a secret. cbzread refuses to start if others can read the config
file, so run `chmod 600` on it. If that is not possible, for example because
Home Manager writes the file, let a password manager supply the address:

    {"name": "Kavita", "url_command": ["pass", "show", "kavita-opds"]}

Addresses that start with `http://` need `"allow_http": true` next to them,
because anyone on the network can then read the key.

Kavita and Codex remember the page you reach, and cbzread never changes it for
pages that it only shows as a thumbnail or loads ahead. For other servers the
page is kept on this computer, like that of local comics.

## Local comics

Comics are grouped by the series named in their `ComicInfo.xml`, or else by the
folder they are in. The page you reach in each comic is kept in
`~/.local/state/cbzread/progress.json`. The reading mode, page fit, cover size and tab you
last chose are in `view.json` next to it, with the pinned pages; a server's key
is left out of those.

## Keys

| Key | Action |
| --- | --- |
| Arrows, `h` `j` `k` `l` | Move the selection; turn pages; scroll in webtoon mode or when zoomed in |
| `Enter` | Open the selected series, comic or page |
| `/`, `Ctrl+F` | Search the library by series, title, creator or publisher; on a server, `Enter` starts the search |
| `Tab`, `Shift+Tab` | Next or previous server, or the local library |
| `r` | Load a server's page again |
| `e` | Show what went wrong, if the library has a button for that; `d` there dismisses it |
| `p` | Pin a server's page, such as a library or collection, as a tab at the top; `p` on that tab unpins it |
| `q` | Go back; in the library, quit |
| `Esc`, `Backspace` | Go back; in the library, `Esc` clears the search |
| `Space`, `Shift+Space`, `Page Down`, `Page Up` | Next or previous page; a screenful in webtoon mode or when zoomed in |
| `Ctrl+D`, `Ctrl+U` | Half a screen down or up |
| `Ctrl+F`, `Ctrl+B` | Same as `Page Down` and `Page Up`; in the library `Ctrl+F` searches |
| `Home` or `gg`, `End` or `G` | First or last |
| `0`, `$` | Start or end of the row, outside the reader |
| `1` `2`, `m` | Pages or webtoon, for all comics; `m` switches |
| `w` | Fit the whole page, its width or its height in the window, for all comics |
| `+` `-` `Ctrl+0` | Larger, smaller or normal covers, in the library |
| `+` `-` `0` | Zoom in, zoom out, reset, in the reader |
| `b` | Blur or unblur the thumbnails on a comic's page, until you quit |
| `n`, `N` | Next or previous issue while reading; at the end of an issue `Enter` also goes to the next |
| `t`, `F9` | Show or hide page thumbnails beside the page |
| `i` | Show or hide the bars |
| `f`, `F11` | Full screen |
| `Ctrl+Q` | Quit |

Clicking the left or right third of a page turns it, and clicking the middle
shows the bars, where the slider jumps to any page. The mouse wheel turns pages,
or scrolls in webtoon mode. `Ctrl` with the wheel zooms at the pointer; drag to
move a zoomed page. In the library it changes the size of the covers.

The back button of a mouse goes back like `q`, but never quits.

The thumbnails on a comic's own page are blurred past the page you have reached,
so that they do not give the story away. Those beside the page while reading are always sharp.

## Build

    nix build

or, in `nix develop` or `devenv shell`:

    go build -tags nox11,novulkan
    go test -tags nox11,novulkan ./...

After changing `go.mod`, set `vendorHash` in `package.nix` to the hash that
`nix build` reports.

## Security

CBZ files are treated as hostile. Nothing is extracted to disk, archive entries,
metadata and image dimensions are capped, and links inside a folder are not
followed. JPEG, PNG, GIF and WebP are decoded in Go, not by C libraries.

Without a server in the config file there are no network connections. With one,
there are only connections to that server: links and redirects to anywhere else
are refused, certificates are always checked, and neither the log nor any
message shows the server's address with its key. Comics from a server are kept in
memory only.
