# Settings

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
| `bubble_order` | `auto`, `left-to-right` or `right-to-left`, see [Speech bubbles](speech-bubbles.md) |
| `cover_size` | From -2 to 5; 0 is normal |
| `rounded_corners` | Whether buttons and the like have round corners; `true` unless set |
| `blur_thumbnails` | Whether unread pages are blurred on a comic's page; `true` unless set |
| `sharp_on_hover` | Whether the one under the mouse pointer is sharp anyway |
| `start_tab` | `local`, or the name of a server or pinned tab; otherwise the one last used |
| `hidden_tabs` | Tabs to leave out at the top: `local`, or names of servers or pinned tabs |
| `keys` | Keys by action, see [Keys](keys.md) |
| `pins` | Pages of a server with their own tab; copy them from `view.json` after pinning them with `p` |

## Themes

`theme` is one of:

- `default` or `light`;
- `tinty`, to use what [tinty](https://github.com/tinted-theming/tinty) applied
  last. A running cbzread follows every `tinty apply` at once, and needs no
  template or hook for it;
- the name of a scheme that tinty has, such as `base16-nord`;
- the path of any base16 or base24 scheme, such as `~/my-scheme.yaml`.

Text that would be hard to read in a scheme's own colors gets more contrast.

## Local comics

Comics are grouped by the series named in their `ComicInfo.xml`, or else by the
folder they are in. The top row of the library has the comics to continue with:
the issue you were last reading in each series, or the next one.

The page you reach in each comic is kept in
`~/.local/state/cbzread/progress.json`. It belongs to the pages themselves, so it
stays when you move or rename a file or change its metadata. Your choices are in
`view.json` next to it, with the pinned pages; a server's key is left out of those.
