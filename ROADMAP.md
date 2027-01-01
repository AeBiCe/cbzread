# Roadmap

Ideas for later. None of these is being worked on.

## A gallery of everything

An "All" tab with the series of the local library and of every server together.

- A server has no list of all its comics, only a tree of pages. Pinned pages can
  say what belongs in the gallery, which also keeps e-books out.
- Sorting needs complete lists, and servers send them in parts. Show local
  comics first and add the rest as it arrives.
- The same series in two places can only be recognized by name, which is not
  reliable. Show both, with a label for where each is from.

## Several servers

More than one entry in `"servers"` already works, with a tab for each. What is
missing is seeing them together: the gallery above, and one search for all.

## OPDS 2.0

The JSON version of [OPDS](https://specs.opds.io/opds-2.0). Worth adding once a
server offers something in it that is missing from OPDS 1.2 with page streaming.
Kavita only has OPDS 1.

## AVIF

Not supported for now. Neither Go nor `golang.org/x/image` can decode it, so it
would take a C library, which hostile files should not reach, or a large new
dependency that runs such a library in a sandbox. Worth another look once comics
in AVIF turn up, or if `golang.org/x/image` gets a decoder.
