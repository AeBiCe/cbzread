# Servers

Any server works that has an OPDS catalog with page streaming (OPDS-PSE), such
as Kavita, Komga or Codex. To add one, choose "Add a server" in an empty library, or
"Library" in the settings. cbzread tries the address, tells what it found there, and
saves it. Or write it in the [config file](settings.md):

    {
      "folders": ["~/Comics"],
      "servers": [{"name": "Kavita", "url": "https://comics.example/api/opds/KEY"}]
    }

In Kavita the address is in your account settings. If a server wants a user name
and password instead of a key, as Komga does, put them in the address:
`https://user:password@comics.example/opds/v1.2/catalog`.

The address is a secret. cbzread does not use one from a config file that others can
read, so run `chmod 600` on that. If that is not possible, for example because
Home Manager writes the file, let a password manager supply the address. The form to
add a server can do this too:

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
