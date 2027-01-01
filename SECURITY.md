# Security

## Reporting a problem

Please do not open a public issue. Use "Report a vulnerability" in the
[Security tab](https://github.com/AeBiCe/cbzread/security) instead. Leave out the
address of your server, since it has your key.

## How cbzread protects you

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
