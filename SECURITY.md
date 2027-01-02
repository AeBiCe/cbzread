# Security

## Reporting a problem

Please do not open a public issue. Use "Report a vulnerability" in the
[Security tab](https://github.com/AeBiCe/cbzread/security) instead. Leave out the
address of your server, since it has your key.

## How cbzread protects you

CBZ files are treated as hostile. Nothing is extracted to disk, archive entries,
metadata and image dimensions are capped, and links inside a folder are not
followed. JPEG, PNG, GIF and WebP are decoded in Go, not by C libraries, and an
image that would take too much memory or time is refused.

The part of cbzread that reads comics and talks to servers runs in a sandbox, made
with Linux's own Landlock and seccomp. In your home folder it can read only your
comic folders and mouse pointer themes, not even its own config file, and write
only to `~/.local/state/cbzread`. Outside it, it can read system files such as
libraries and `/etc`, and the command lines of other programs. It cannot start
other programs, or change the permissions, owner, times or attributes of any file. Nor can
it change the limits or priority of your other programs, or use memory, queues or keys that
they share.
Of your environment variables, it only gets those it needs.

Without a server it has no network. With one it can make TCP connections only to
that server's port, and look up names, for which UDP stays open. If the address
comes from a `url_command` or there is a proxy, the port is not known in advance
and any is allowed.

A second, small process outside the sandbox starts the first one, and gives it the
addresses of your servers and the theme. It never reads a comic. When you open a
single comic, it also looks up the names of those next to it, and lets the reader read
those.

The sandbox cannot be changed while the reader runs. So for a folder that you add in the
meantime, the second process lists the CBZ files in it and opens them for the reader, one
at a time and only for reading. It does so for no other folder, file type or link that
leads out of the folder. The next time cbzread starts, the folder is part of the sandbox
like the others.

The reader cannot save a download by itself either. It asks the second process for a new
file, which that makes in the folder that you picked for downloads and passes on open. If
you pick another one for a single download, the reader can make files there as well until
you quit. The reader says what the comic and its series are called, but the second process
turns that into the name of a CBZ file and at most one folder. It never replaces a file, and
removes those that are not complete. So a reader that was taken over can fill the disk with
new CBZ files there, but not change those you have. Before a download is kept, the reader
checks that it is a comic.

The second process is also the only one that can add folders and servers, which it
keeps in `~/.config/cbzread/added.json`, readable only by you. The reader can ask
for a window to add one, but has no say in what is added, because a hostile comic or
server may have taken it over. All it can do by itself is remove something that you
added in the program, put that back, or add the folder that you started cbzread
with. The windows are processes with sandboxes of their own:

- The file picker can see the names of all files, but not read your comics or the
  addresses of your servers, and has no network. The reader can make it appear at any time,
  so it ignores input for the first half second and while a key is held down. Of your keys,
  it only uses those in `config.json`, as the reader could change the others.
- The form for a server, in which you type its address, cannot read your comics or
  the addresses of other servers, and has no network.
- The address is tried by a third process, which shows no window, cannot read your
  comics or settings, and has the same network rules as the reader, for that one
  server.

Folders that have cbzread's own settings in them cannot be added in the program, so
that the reader never gets to see the addresses there. A folder in `config.json`, or
one that you open without adding it, is not checked for this.

Linux needs Landlock version 9 for all of this. With an older one, cbzread says
what is missing and runs with the rest. Should the sandbox get in the way of your
graphics driver, `cbzread -no-sandbox` shows whether that is the reason.

Without a server there are no network connections. With one,
there are only connections to that server: links and redirects to anywhere else
are refused, certificates are always checked, and neither the log nor any
message shows the server's address with its key. Comics from a server are kept in
memory only, unless you download them.

## Review of 2027-01-02

This review was done by Claude, an AI model, for everything between commits `50ec3a2` and
`aebd50b`: adding folders and servers in the program, comics outside the sandbox, and
downloads. The threat model is that of the review below. The code outside the sandbox, the
sandbox and the downloads were read closely; the interface only where it handles files,
stored data or the log. There was no fuzzing and no test with a real server.

No way was found for a comic or a server to take over the reader. The three findings are
about what a reader could do that was taken over some other way. Each was reproduced, and has
a test now.

1. **The reader could interfere with other programs (medium, fixed).** Landlock does not
   cover `prlimit`, `setpriority` or System V shared memory. From inside the sandbox, the
   largest file that another program could write was set to 0 bytes. The filter now refuses
   these calls and similar ones, apart from those about the reader's own process. This was
   missed in the review below.
2. **The reader could influence what is picked (medium to low, fixed).** The file picker used
   the keys stored in `~/.local/state/cbzread`, where the reader can write. With "add this
   folder" on the space bar, and the window opened while someone turned pages, one key press
   added the folder that it started in. What the picker does now is described above.
3. **A link hid cbzread's settings (low, fixed).** If `config.json` was a symbolic link, the
   folder that it led to could be added to the library.

## Review of 2027-01-01

A security review was carried out on 2027-01-01, against commit `50ec3a2`, on
Linux 7.3 with Landlock version 11 (so the sandbox was complete). The threat
model is the one the design assumes: a hostile comic, or a hostile server,
takes over the reader process through a decoder or parser bug, and the sandbox
then has to keep it from reaching the network or the rest of the disk. Each
finding below was reproduced with a proof of concept.

All findings but number 7 have been fixed since. The text is that of the review,
with what was done about each finding under "Status".

Severity is this reviewer's judgement, not a CVSS score. "High" means the
program's main promise is broken; "Medium" means a real but narrower problem;
"Low" means defence in depth or a small leak.

### What held up

The following were tested and behaved as the README describes: page names are
never used as file-system paths, and nothing is written out of the archive, so
a `../` or absolute entry name cannot plant a file; `encoding/xml` does not
resolve external entities, so ComicInfo.xml and feeds cannot do XXE; feed links,
redirects and page addresses are all held to the catalogue's own origin; plain
HTTP needs `allow_http`; the key is kept out of logs, errors and `view.json`;
and the confined reader could not open another port over ordinary TCP (Landlock
refused it even through io_uring), could not make a UDP socket without a server,
could not `exec`, could not read the secret file's contents, could not create a
symlink, and could not read another process's environment.

### 1. io_uring defeats the socket filter, so MPTCP escapes the network rules — High

[CWE-693: Protection Mechanism Failure](https://cwe.mitre.org/data/definitions/693.html),
with [CWE-200](https://cwe.mitre.org/data/definitions/200.html) as the payoff.

The seccomp filter in `internal/sandbox/seccomp.go` exists precisely to stop
Multipath TCP, which Landlock's TCP rules do not cover. But it only inspects the
`socket` system call. `io_uring_setup` and `io_uring_enter` are not filtered, and
`IORING_OP_SOCKET` creates a socket without ever calling `socket`. A proof of
concept running inside the real sandbox used io_uring to make an
`AF_INET`/`SOCK_STREAM`/`IPPROTO_MPTCP` socket, connected it to a port that was
**not** allowed, and sent data, which the listener received — in every
configuration (no server, and a server on 443). The same code with ordinary TCP
(protocol 0) was refused by Landlock, which confirms the hole is MPTCP reaching
the connect path that Landlock ignores, exactly what the filter was meant to
prevent.

Impact: a compromised reader can open a connection to any host and port and send
the OPDS key or the comics there, which is the one thing the sandbox is supposed
to make impossible.

Fix: deny `io_uring_setup` (and, to be safe, `io_uring_enter` and
`io_uring_register`) in the seccomp program, returning `ENOSYS`; the reader does
not use io_uring. Blocking the creation of MPTCP sockets only through `socket`
is not enough while another way to create sockets is open.

**Status: fixed.** The filter now refuses all three `io_uring` calls with `ENOSYS`.
It also refuses TCP Fast Open, which connects without the `connect` system call;
Landlock version 11 stops that by itself, but older ones may not.

### 2. The library scan can be frozen by an amplification bomb — High

[CWE-409: Improper Handling of Highly Compressed Data](https://cwe.mitre.org/data/definitions/409.html),
a form of [CWE-400](https://cwe.mitre.org/data/definitions/400.html).

`internal/comic/comic.go` reads and XML-parses **every** archive entry whose name
is `ComicInfo.xml`, not just the first. A CBZ can have many central-directory
entries that all point at one small, highly compressible 1 MiB deflate blob. A
30 KB file with 500 such entries took about 15 seconds of CPU and churned about
33 GB of allocations in the scanner; the entry cap of 20000 scales that to
minutes of solid CPU for one file. The scan runs on its own, over every
configured folder, the moment the library is opened, and it handles files one at
a time, so a single planted comic stalls the whole library and keeps a core
busy. (Resident memory stays low because each copy is freed, so this is a
time/CPU denial of service, not a memory one.)

Fix: parse at most one ComicInfo.xml per archive (stop after the first, or skip
duplicate names), and consider a ceiling on total bytes decompressed per file.

**Status: fixed.** Only the first ComicInfo.xml of an archive is read.

### 3. Large images are fully decoded before they are scaled down — Medium

[CWE-789: Memory Allocation with Excessive Size Value](https://cwe.mitre.org/data/definitions/789.html),
a form of [CWE-400](https://cwe.mitre.org/data/definitions/400.html).

`internal/pix` checks dimensions with `Size` against `maxPixels` (80 million) and
`maxSide` (200000), but `decode` then decodes the whole image at full resolution
before scaling. The `shrink` shortcut only helps JPEG (`*image.YCbCr`). A
sub-kilobyte 16-bit RGBA PNG of 8000×10000 forced about 0.7 GB of resident
memory just to make a 200×300 thumbnail, and about 3.3 GB to show the full page;
a 1-bit PNG of the same size still reached 2.8 GB for the page. Several cache
workers decode at once, and `acquire` always lets a single image through
whatever its size, so a comic full of such pages can drive memory high.

Fix: lower `maxPixels` (80 MP at 16-bit RGBA is ~640 MB for the source buffer
alone), and/or decode into a budget and downscale progressively for the large
non-JPEG formats as well.

**Status: fixed.** An image that would take more than 384 MB to decode is refused,
which rules out 80 million pixels at 16 bits, and images decoded at the same time
share that limit. Scaling no longer needs a copy of the whole image; that had taken
most of the memory. The largest page still allowed peaked at about 570 MB.

### 4. A progressive JPEG can burn CPU out of all proportion to its size — Medium

[CWE-400: Uncontrolled Resource Consumption](https://cwe.mitre.org/data/definitions/400.html).

A progressive JPEG near the pixel limit with thousands of near-empty scans passes
the `Size` check cheaply, but decoding it — even only to draw a thumbnail — runs
every scan. A JPEG that compressed to under 1 KB inside the CBZ took about 13
seconds of CPU for one thumbnail. This compounds finding 3: pages are decoded
for thumbnails and for the reader both.

Fix: bound the work a single decode may do (a scan-count or wall-clock limit), or
lower the pixel budget so fewer, smaller decodes are possible.

**Status: fixed.** A JPEG may have at most 100 scans, and fewer if it is large.
The slowest one tried within those limits took 0.7 seconds.

### 5. The sandbox does not stop metadata changes to arbitrary files — Medium

[CWE-281: Improper Preservation of Permissions](https://cwe.mitre.org/data/definitions/281.html),
with [CWE-693](https://cwe.mitre.org/data/definitions/693.html).

Landlock governs access to file *contents* and the directory tree, but not
metadata system calls. From inside the sandbox, the proof of concept changed the
mode of a file in the home folder that was far outside any allowed path
(`-rw-------` became `-rw-r--r--`), and likewise changed its timestamps and set
an extended attribute. The README says the reader can "write only to
`~/.local/state/cbzread`", which a reader should not be able to contradict by
relabelling or re-timing the user's files.

Fix: note the limit in the README, and, since the reader needs none of them,
seccomp-deny `chmod`/`fchmodat`, `utimensat`/`futimesat`, `chown`/`fchownat` and
`setxattr`/`fsetxattr`/`lsetxattr`.

**Status: fixed.** The filter refuses all of these, their newer variants such as
`fchmodat2` and `setxattrat`, and the `ioctl` calls that set a file's flags.

### 6. The reader inherits the whole environment — Low

[CWE-526: Cleartext Storage of Sensitive Information in an Environment Variable](https://cwe.mitre.org/data/definitions/526.html).

`start` in `parent.go` passes `os.Environ()` to the confined reader. The OPDS key
is correctly kept out of the environment and delivered over the socket, but any
other secret the user happens to keep in an environment variable is readable by a
reader that a comic has taken over.

Fix: give the reader a minimal environment — the Wayland and XDG variables the
toolkit needs, and `MESA_SHADER_CACHE_DISABLE` — rather than the parent's whole
environment.

**Status: fixed.** The reader and the file picker get a short list of variables.
Proxy settings are on it for the reader, since it needs those, even if they have a
password. With `-no-sandbox` they still get everything.

### 7. Other processes' command lines are readable — Low

[CWE-200: Exposure of Sensitive Information](https://cwe.mitre.org/data/definitions/200.html).

`/proc` is on the read allow-list, so the confined reader could read another
process's `/proc/<pid>/cmdline`. (`/proc/<pid>/environ` was refused, by Yama and
the file's own ownership.) Command lines can carry secrets passed as arguments.
This is minor and hard to avoid while `/proc` is needed for the Go runtime and
the graphics stack; it is recorded for completeness.

**Status: not fixed.** Graphics drivers and the C library read `/proc`, and Landlock
cannot allow a process only its own part of it. Do not pass secrets to programs as
arguments; every other program you run can see those as well.

### 8. The parent starts a goroutine per request with no limit — Low

[CWE-770: Allocation of Resources Without Limits or Throttling](https://cwe.mitre.org/data/definitions/770.html).

`serve` in `link.go` launches a goroutine for each request the reader sends. A
compromised reader could flood the parent, which runs outside the sandbox. In
practice this is bounded by the socket and by `Pdeathsig` (the reader dies with
the parent), so the risk is small, but a simple cap would remove it.

**Status: fixed.** The parent handles at most 16 requests at once, and refuses any
that is longer than 4 KB. The answer of the file picker is limited too.
