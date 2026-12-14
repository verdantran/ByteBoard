# AI disclosure

Most of ByteBoard was created with AI. The server, the dashboard, the enclosure script, most of the documentation
and the firmware's features beyond the original port were written by Claude, Anthropic's AI model, in Claude Code
under my direction. It wasn't a one-shot: I decided what to build and how it should behave, tried it on the
hardware, and asked for changes over many commits.

Not all of it is AI-written. The firmware is a fork of [tidbyt/hdk](https://github.com/tidbyt/hdk), written by
Tidbyt, and was ported to the Adafruit MatrixPortal S3 by hand. The first version of the server was written by
hand too, before it was rewritten in Go.

Building software this way is still new. Code written like this can look right and pass its tests while being
wrong in ways that only show in use. Two examples from this project: auto-rotate turned the picture upside down
until it was tried on a real board, because the accelerometer's sign was the wrong way round; and a change that
kept animations playing through transitions built and ran cleanly, but left the board too short of memory for its
buttons to reach the server. Decide whether you're comfortable with that before building one; the next section
says what's been checked and what hasn't.

## What's been checked

- **Security reviews.** Done by AI agents reading the code, looking at what someone on the network, a malicious
  web page, a paired device or an app repository could make the server or the board do. [SECURITY.md](docs/SECURITY.md)
  says how to report a problem.
- **Privacy checks.** The repository and its whole history were scanned for secrets and personal details before
  it was made public.
- **Tests.** The server has unit tests for its API, the rotation, schedules, pairing, buttons and reactions, run
  with Go's race detector. Changes to the dashboard are tried in a real browser against a test server and a
  simulated matrix.
- **CI** builds the firmware on every change to it.
- **Real use.** It runs day to day on a MatrixPortal S3 with a 64×32 panel in the printed case.

## What that doesn't mean

None of this is an independent audit. The reviews were done by the same kind of tool that wrote the code, and
both can miss the same things. The firmware has no automated tests of its own, and the server's tests are run
before changes are merged but not yet by CI. It has been run on one board and one panel; other panels, power
supplies and networks haven't been tried.

So please do your own due diligence, especially before you put the server anywhere it can be reached from the
internet, install apps from repositories you don't know (apps run code on your server), or store a WiFi password
on the board. Read the parts you rely on, and report anything you find (see [SECURITY.md](docs/SECURITY.md)).

ByteBoard comes with no warranty, as the [LICENSE](LICENSE) says.
