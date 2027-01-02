# Settings

Press `,` for the settings. Everything can be changed there. If you prefer a file, the
same can be set in `~/.config/cbzread/config.json`, which cbzread reads but never
writes to. What is set there is what it starts with every time, and changes to it in
the program last until you quit.

    {
      "folders": ["~/Comics"],
      "theme": "tinty",
      "reading_mode": "two-pages",
      "fit": "width",
      "cover_size": 1,
      "text_size": 110,
      "sort": "last-read",
      "unread_only": false,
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
| `folders` | Folders with your comics |
| `servers` | See [Servers](servers.md) |
| `downloads` | The folder for comics that you download from a server; part of the library too |
| `ask_download_folder` | Whether to ask where to save each download; `false` unless set |
| `theme` | See below |
| `reading_mode` | `one-page`, `two-pages` or `webtoon` |
| `fit` | `page` or `width` |
| `bubble_order` | `auto`, `left-to-right` or `right-to-left`, see [Speech bubbles](speech-bubbles.md) |
| `cover_size` | From -2 to 5; 0 is normal |
| `text_size` | In percent, from 80 to 200 |
| `sort` | The order of the series in your folders: `name`, `last-read` or `added` |
| `unread_only` | Whether to leave out the series that you have finished |
| `rounded_corners` | Whether buttons and the like have round corners; `true` unless set |
| `blur_thumbnails` | Whether unread pages are blurred on a comic's page; `true` unless set |
| `sharp_on_hover` | Whether the one under the mouse pointer is sharp anyway |
| `start_tab` | `local`, or the name of a server or pinned tab; otherwise the one last used |
| `hidden_tabs` | Tabs to leave out at the top: `local`, or names of servers or pinned tabs |
| `keys` | Keys by action, see [Keys](keys.md) |
| `pins` | Folders and pages of a server with their own tab. A folder is `{"folder": "~/Comics", "title": "Comics"}`, and has to be one of the library's. Copy the others from `~/.local/state/cbzread/view.json` after pinning them with `p` |

`reading_mode` and `fit` are for all series in which you have not chosen something else
while reading. The menu of the ☰ button can use the choice for one series for all.

If there is a mistake in the file, cbzread says what it is, and can go on without it.

## Folders and servers

Without any, cbzread asks for them when it starts. Later, they are in the settings
under "Library", and `o` in the library adds a folder too. Each folder has
its own section. Point at its name to pin it, which gives it a tab of its own, or to remove
it from the library; the files stay. `p` does the former for the folder of the selected
series. What you add there is kept in `~/.config/cbzread/added.json`, next to
`config.json`. Only you can read that file, because the addresses of servers are in it.
cbzread starts again after adding a server, because its [sandbox](../SECURITY.md) cannot
be opened up while it runs. It does not accept a folder that has its own settings in it,
such as your whole home folder.

## Themes

`theme` is one of:

- `default`, which is dark, or `light`;
- `tinty`, to use what [tinty](https://github.com/tinted-theming/tinty) applied
  last. A running cbzread follows every `tinty apply` at once, and needs no
  template or hook for it;
- the name of a scheme that tinty has, such as `base16-nord`;
- the path of any base16 or base24 scheme, such as `~/my-scheme.yaml`.

The settings let you pick from tinty's schemes, or a file.

Text that would be hard to read in a scheme's own colors gets more contrast.

## Local comics

Comics are grouped by the series named in their `ComicInfo.xml`, or else by the
folder they are in. A bar on each cover shows how much of it
you have read. The top row of the library has the comics to continue with:
the issue you were last reading in each series, or the next one.

The page you reach in each comic is kept in
`~/.local/state/cbzread/progress.json`. It belongs to the pages themselves, so it
stays when you move or rename a file or change its metadata. Your choices are in
`view.json` next to it, with the pinned pages; a server's key is left out of those.
