# Keys

`H` shows these too, and so do most buttons when the pointer rests on them. `F10`, or the
☰ button, has a menu of what there is no button for, such as how pages are shown. All
keys can be changed in the settings, or with `"keys"` in the [config file](settings.md),
where the first column is the name. `Esc` always goes back.

The window to pick a file or folder only uses the keys in the config file, for
[safety](../SECURITY.md).

Nothing is highlighted until you move with the keys. The first one only shows where you
are, and a click hides it again.

| Action | Keys | What it does |
| --- | --- | --- |
| `help` | `H` `?` | Show the keys |
| `menu` | `F10` | Show what can be done here |
| `settings` | `,` | Settings |
| `back` | `q` `Backspace` | Go back; in the library, quit |
| `quit` | `Ctrl+q` | Quit |
| `fullscreen` | `f` `F11` | Full screen |
| `undo` | `Ctrl+z` | Undo, while a message offers it |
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
| `open` | `o` | Open a comic in a new window, or add a folder to the library |
| `refresh` | `r` | Look for changes |
| `pin` | `p` | Pin a folder, or a page of a server, as a tab |
| `covers_larger` | `+` `=` `Ctrl++` `Ctrl+=` | Larger covers |
| `covers_smaller` | `-` `Ctrl+-` | Smaller covers |
| `covers_normal` | `Ctrl+0` | Normal covers |
| `mark_read` | `u` | Mark a comic as read or unread |
| `mark_all_read` | `U` | Mark the whole series |
| `download` | `d` | Download a comic from a server, or stop that |
| `download_all` | `D` | Download the whole series |
| `blur` | `b` | Blur unread pages, or not |
| `problems` | `e` | Show what went wrong |
| `dismiss_problems` | `d` | Hide what went wrong |
| `one_page` | `1` | One page |
| `two_pages` | `2` | Two pages |
| `webtoon` | `3` | Webtoon |
| `next_mode` | `m` | Next way to show pages |
| `shift_pairs` | `s` | Shift the pairs of pages |
| `fit` | `w` | Fit the page or its width |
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
shows the bars, where the slider jumps to any page. On a touchscreen, swipe to turn
a page and use two fingers to zoom. The mouse wheel turns pages,
or scrolls in webtoon mode. `Ctrl` with the wheel zooms at the pointer; drag to
move a zoomed page. In the library it changes the size of the covers.

The back button of a mouse and `Backspace` go back like `q`, but never quit.

A comic that was opened by its file name, as in `cbzread "Some Comic.cbz"`, has no
library to go back to. There, `q` closes cbzread.

Only reading moves your place in a comic. If you jump to a page with the slider or a
thumbnail, that is a look: your place stays until you turn a page there, and a button
goes back to it.

The thumbnails on a comic's own page are blurred past the page you have reached,
so that they do not give the story away. Those beside the page while reading are always sharp.
