# Changelog

## 0.1.0 - 2026-12-07

The first version: simple mode (`Yard`, `Replay`), advanced mode (`OutdoorsClient`), and a fake unit for tests (package
`outdoorstest`).

- Each trailer's load: `Load.PerTrailer` is a slice of `TrailerLoad` (`Position` `front` or `rear`, `State`, `Band`,
  `Text`), front first, when the unit tells it of a rig of two; empty when it does not (a row without a position is left
  out). A visit's `Describe()` then adds a line `load by trailer: front trailer 50-75 % full; rear trailer not visible`
  when the trailers are not loaded alike or one of them cannot be seen.
- The doubt `pieces` (near the camera it was boxed in pieces, and the pieces were joined to it) is a note, as
  `one_camera`, `stitched` and `merged` are: a visit with it can be complete, and `Describe()` lists it under `note:`.
- Secrets: a message shows of an address only what lies between the last `@` and the first `?` or `#` after `://`
  (nothing after `://` when that `@` comes later). An error keeps a library's error as its cause only when no address
  with a secret is named in it or in what it wraps; else the first error below that names none (`errors.Is` still finds
  `context.Canceled`; `errors.As` no longer finds a `*url.Error` that named a secret).
- `Options.Token` and header values are sent without the blanks and tabs at their ends; a token of blanks is none (no
  `Authorization`). A header name that is no token of RFC 9110 is `invalid_param` (field `headers`) when the client is
  made.
- Recording addresses begin with `http://` or `https://` in any case, and are checked before anything is asked: an ASCII
  host or `[IPv6]`, a port up to 65535, no blank, control character or `\`; a `@` before the path is `no user or
  password in a recording's address`. A redirect is followed only to an address that passes the same checks. Of an
  error reply at most 2^20 bytes of the body are read, from the unit too.
- A stream that is opened again does not wait when the unit asks for more than 30 s: the error comes at once.
- `FramesOptions.Every` is 0 (every frame) to 86400; any other value is `invalid_param` before anything is asked, also
  without `Since`.
- `Save`, `Export` and `ExportLog` read the export as a file: CR LF, byte order marks and blanks at the ends of lines,
  and blank lines, go; a line over 64 MiB is a `decode` error. An export whose first line has another schema is a
  `decode` error and leaves no file. `Saved.Kinds` counts a kind that is no text as `None`, and events with an empty id
  are told apart by their time, kind, place, stream and visit.
- `Counts` of a recording saved without visits says so (`no_data`) also when no times are given.
- Gzip recordings may hold any number of empty members; a read that fails where the next member would begin is that
  error.
- `outdoorstest.FakeUnit` answers as the unit: seconds with up to 20 decimals, the last point of a path that `step`
  thins, the ends of a page when the data lies beyond the one given, and the parameters checked in the unit's order.
- When the caller's context ends, or the client is closed, while the body of an error reply is read, that is the error.
  A nil `*http.Transport` in `http.DefaultTransport` no longer makes the SDK panic.
