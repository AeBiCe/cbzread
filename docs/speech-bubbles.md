# Speech bubbles

An experiment: with the tag `bubbles`, cbzread finds the speech bubbles on a page
and enlarges them one at a time.

    nix build .#bubbles
    go build -tags nox11,novulkan,bubbles

`z` goes to the next bubble and `Z` to the previous one. After the first, the
arrow keys and `Space` do the same, until `Escape`. Clicking on a bubble enlarges
it too. In webtoon mode it scrolls to the next bubble; if that is far away, it first
scrolls by a screen, so that you do not miss what is in between. The order comes from the borders of the
panels, and can be wrong in unusual layouts.

Manga whose `ComicInfo.xml` has `<Manga>YesAndRightToLeft</Manga>` is read from
right to left. Comics streamed from a server do not say that; for those, there is
a setting. It is only about the bubbles, and does not turn pages the other way.

It all happens on this computer, inside the sandbox. A normal build has none of
it: neither the model (see [its README](../internal/bubbles/README.md)) nor the library.
