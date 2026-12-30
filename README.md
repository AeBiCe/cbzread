# cbzread

A small, native comic book reader for Wayland. It reads CBZ files, and streams
comics from servers such as Kavita without downloading them.

    cbzread ~/Comics              # browse a folder
    cbzread "Some Comic.cbz"      # read one comic, from where you left off

The package has an entry for your app launcher, which can also open `.cbz` files
from a file manager. In the library, `o` or the "Open…" button shows a picker for
both comics and folders. What you pick opens in a window of its own; to keep a
folder in the library, list it in the config file.

Without arguments it shows the folders listed in `~/.config/cbzread/config.json`:

    {"folders": ["~/Comics"]}

Press `H` for all keys, and `,` or the button at the top right for the settings.

## Settings

What you change in the program is remembered in `~/.local/state/cbzread/view.json`.
Everything can also be set in `config.json`, which cbzread never writes to. What
is set there is what it starts with every time, and changes to it in the program
last until you quit.

    {
      "folders": ["~/Comics"],
      "theme": "tinty",
      "reading_mode": "two-pages",
      "fit": "width",
      "cover_size": 1,
      "rounded_corners": false,
      "blur_thumbnails": true,
      "sharp_on_hover": true,
      "start_tab": "Kavita",
      "hidden_tabs": ["local"],
      "keys": {"next_issue": ["x", "Ctrl+Right"], "blur": []},
      "pins": [{"server": "Kavita", "title": "Comics", "page": "/api/opds/{key0}/libraries/1"}]
    }

| Setting | Values |
| --- | --- |
| `theme` | See below |
| `reading_mode` | `one-page`, `two-pages` or `webtoon` |
| `fit` | `page`, `width` or `height` |
| `bubble_order` | `auto`, `left-to-right` or `right-to-left`, see [Speech bubbles](#speech-bubbles) |
| `cover_size` | From -2 to 5; 0 is normal |
| `rounded_corners` | Whether buttons and the like have round corners; `true` unless set |
| `blur_thumbnails` | Whether unread pages are blurred on a comic's page; `true` unless set |
| `sharp_on_hover` | Whether the one under the mouse pointer is sharp anyway |
| `start_tab` | `local`, or the name of a server or pinned tab; otherwise the one last used |
| `hidden_tabs` | Tabs to leave out at the top: `local`, or names of servers or pinned tabs |
| `keys` | Keys by action, see [Keys](#keys) |
| `pins` | Pages of a server with their own tab; copy them from `view.json` after pinning them with `p` |

### Themes

`theme` is one of:

- `default` or `light`;
- `tinty`, to use what [tinty](https://github.com/tinted-theming/tinty) applied
  last. A running cbzread follows every `tinty apply` at once, and needs no
  template or hook for it;
- the name of a scheme that tinty has, such as `base16-nord`;
- the path of any base16 or base24 scheme, such as `~/my-scheme.yaml`.

Text that would be hard to read in a scheme's own colors gets more contrast.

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

This works in both directions. When you come back to the window or to a series, or
open a comic, cbzread asks the server how far you are, unless it did so in the
last seconds. So you can go on where you stopped on your phone. For any other page,
`r` loads it again.

The top row of a server's first page has what to continue with, if the server
lists that. In Kavita this is "On Deck", which has to be on your dashboard there.
Pinned tabs have the same row, with what you are reading anywhere on that server.

Marking a whole series sends Kavita one request for each issue, which can take a
while for a long one. cbzread shows how many are left, and waits up to two minutes
for them when you quit.

## Local comics

Comics are grouped by the series named in their `ComicInfo.xml`, or else by the
folder they are in. The top row of the library has the comics to continue with:
the issue you were last reading in each series, or the next one.

The page you reach in each comic is kept in
`~/.local/state/cbzread/progress.json`. It belongs to the pages themselves, so it
stays when you move or rename a file or change its metadata. Your choices are in
`view.json` next to it, with the pinned pages; a server's key is left out of those.

## Keys

`H` shows these too. All of them can be changed in the settings, or with `"keys"`
in the config file, where the first column is the name. `Esc` always goes back.

| Action | Keys | What it does |
| --- | --- | --- |
| `help` | `H` `?` | Show the keys |
| `settings` | `,` | Settings |
| `back` | `q` `Backspace` | Go back; in the library, quit |
| `quit` | `Ctrl+q` | Quit |
| `fullscreen` | `f` `F11` | Full screen |
| `left` | `Left` `h` | Left, or previous page |
| `right` | `Right` `l` | Right, or next page |
| `up` | `Up` `k` | Up |
| `down` | `Down` `j` | Down |
| `page_down` | `PageDown` `Space` `Ctrl+f` | A screen down |
| `page_up` | `PageUp` `Shift+Space` `Ctrl+b` | A screen up |
| `half_page_down` | `Ctrl+d` | Half a screen down |
| `half_page_up` | `Ctrl+u` | Half a screen up |
| `first` | `Home` `g g` | To the first |
| `last` | `End` `G` | To the last |
| `row_start` | `0` | Start of the row |
| `row_end` | `$` | End of the row |
| `select` | `Enter` | Open; at the end of an issue, the next |
| `search` | `/` `Ctrl+f` | Search |
| `next_tab` | `Tab` | Next tab |
| `previous_tab` | `Shift+Tab` | Previous tab |
| `continue` | `c` | Continue the comic read last |
| `open` | `o` | Open a comic or folder |
| `refresh` | `r` | Look for changes |
| `pin` | `p` | Pin a server's page as a tab |
| `covers_larger` | `+` `=` `Ctrl++` `Ctrl+=` | Larger covers |
| `covers_smaller` | `-` `Ctrl+-` | Smaller covers |
| `covers_normal` | `Ctrl+0` | Normal covers |
| `mark_read` | `u` | Mark a comic as read or unread |
| `mark_all_read` | `U` | Mark the whole series |
| `blur` | `b` | Blur unread pages, or not |
| `problems` | `e` | Show what went wrong |
| `dismiss_problems` | `d` | Dismiss what went wrong |
| `one_page` | `1` | One page |
| `two_pages` | `2` | Two pages |
| `webtoon` | `3` | Webtoon |
| `next_mode` | `m` | Next way to show pages |
| `shift_pairs` | `s` | Shift the pairs of pages |
| `fit` | `w` | Fit the page, its width or height |
| `next_issue` | `n` | Next issue |
| `previous_issue` | `N` | Previous issue |
| `thumbnails` | `t` `F9` | Thumbnails beside the page |
| `bars` | `i` | Show or hide the bars |
| `zoom_in` | `+` `=` `Ctrl++` `Ctrl+=` | Zoom in |
| `zoom_out` | `-` `Ctrl+-` | Zoom out |
| `zoom_reset` | `0` `Ctrl+0` | Normal size |

In the config file, `x` is the key alone and `X` is with Shift. Others are written
like `Ctrl+x`, `Alt+Shift+x`, `Shift+Space`, `PageDown`, `Enter`, `Backspace`, `F5`
or `Left`. Two keys after each other have a space between them, as in `"g g"`. An
empty list turns an action off. A key that you give to an action is taken from any
other that has it by default.

With two pages, the cover and wide pages stand alone. If the pairs do not match
up, `s` shifts them. The mouse pointer disappears when it rests on a page.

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

### Speech bubbles

An experiment: with the tag `bubbles`, cbzread finds the speech bubbles on a page
and enlarges them one at a time.

    nix build .#bubbles
    go build -tags nox11,novulkan,bubbles

`z` goes to the next bubble and `Z` to the previous one. After the first, the
arrow keys and `Space` do the same, until `Escape`. Clicking on a bubble enlarges
it too. It does not work in webtoon mode. The order comes from the borders of the
panels, and can be wrong in unusual layouts.

Manga whose `ComicInfo.xml` has `<Manga>YesAndRightToLeft</Manga>` is read from
right to left. Comics streamed from a server do not say that; for those, there is
a setting. It is only about the bubbles, and does not turn pages the other way.

It all happens on this computer, inside the sandbox. A normal build has none of
it: neither the model (see `internal/bubbles/README.md`) nor the library.

After changing `go.mod`, set `vendorHash` in `package.nix` to the hash that
`nix build` reports.

## Security

CBZ files are treated as hostile. Nothing is extracted to disk, archive entries,
metadata and image dimensions are capped, and links inside a folder are not
followed. JPEG, PNG, GIF and WebP are decoded in Go, not by C libraries.

The part of cbzread that reads comics and talks to servers runs in a sandbox, made
with Linux's own Landlock and seccomp. In your home folder it can read only your
comic folders and mouse pointer themes, not even its own config file, and write
only to `~/.local/state/cbzread`. Outside it, it can read system files such as
libraries and `/etc`. It cannot start other programs.

Without a server it has no network. With one it can make TCP connections only to
that server's port, and look up names, for which UDP stays open. If the address
comes from a `url_command` or there is a proxy, the port is not known in advance
and any is allowed.

A second, small process outside the sandbox starts the first one, and gives it the
addresses of your servers and the theme. It never touches a comic.

The file picker has a sandbox of its own. It can see the names of all files, but
not read them, and it has no network.

Linux needs Landlock version 9 for all of this. With an older one, cbzread says
what is missing and runs with the rest. Should the sandbox get in the way of your
graphics driver, `cbzread -no-sandbox` shows whether that is the reason.

Without a server in the config file there are no network connections. With one,
there are only connections to that server: links and redirects to anywhere else
are refused, certificates are always checked, and neither the log nor any
message shows the server's address with its key. Comics from a server are kept in
memory only.
