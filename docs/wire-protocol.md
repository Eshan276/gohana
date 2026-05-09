# Wire protocol

gohana speaks a deliberately tiny TCP protocol. The goal is to be implementable in any language in under 50 lines, not to be feature-rich. Postgres-wire compatibility is a [roadmap item](../ROADMAP.md), not the current implementation.

## Framing

Every message — in either direction — is:

```
+--------+----------+
| length | payload  |
| u32 BE | N bytes  |
+--------+----------+
```

- `length` is a 4-byte big-endian unsigned integer.
- `payload` is exactly `length` bytes of UTF-8 text.
- The protocol is strictly request/response. Each connection is a half-duplex sequence of (request, response, request, response, …). No pipelining, no out-of-order responses.
- The maximum frame size is **16 MiB**. Larger frames are rejected.

There is **no handshake**, no version negotiation, no authentication. The server speaks the same protocol from byte 0.

## Request

The payload is a single SQL statement. Trailing semicolons are allowed but optional. Whitespace and SQL comments (`-- ...`) are stripped by the parser.

A request **does not** include any framing header beyond the length prefix. There are no message-type bytes, no transaction IDs, no parameter binding — those are the kinds of things the Postgres protocol has and we don't.

## Response

The payload is a UTF-8 text rendering of either:

- A **success message** for DDL/DML — e.g.  `CREATE TABLE t\n`, `INSERT 3\n`, `UPDATE 1\n`, `DELETE 7\n`.
- A **result table** for `SELECT` — pipe-aligned columns, an underline row, the data rows, and a trailing `(N rows)\n`.
- An **error** prefixed with `ERROR: ` — e.g.  `ERROR: unknown column foo\n`.

Result text format is intended for humans to read in a terminal. The benchmark harness, which needs structured rows, **bypasses the wire** and uses `session.Session.ExecuteSelect()` directly. If you need binary-faithful results from a wire client, that's also a [roadmap item](../ROADMAP.md) — Apache Arrow result format is the planned answer.

## Reference client (Go)

```go
package main

import (
    "encoding/binary"
    "fmt"
    "io"
    "net"
)

func write(c net.Conn, sql string) error {
    var hdr [4]byte
    binary.BigEndian.PutUint32(hdr[:], uint32(len(sql)))
    if _, err := c.Write(hdr[:]); err != nil { return err }
    _, err := io.WriteString(c, sql)
    return err
}

func read(c net.Conn) (string, error) {
    var hdr [4]byte
    if _, err := io.ReadFull(c, hdr[:]); err != nil { return "", err }
    n := binary.BigEndian.Uint32(hdr[:])
    buf := make([]byte, n)
    if _, err := io.ReadFull(c, buf); err != nil { return "", err }
    return string(buf), nil
}

func main() {
    c, _ := net.Dial("tcp", "127.0.0.1:7878")
    defer c.Close()
    write(c, "SELECT 1+1")
    out, _ := read(c)
    fmt.Print(out)
}
```

The implementation in the gohana repo is the same idea: see [`internal/wire/server.go`](../internal/wire/server.go) for the server side and [`cmd/wireclient/main.go`](../cmd/wireclient/main.go) for a one-shot CLI client.

## Reference client (Python)

```python
import socket
import struct

def query(host: str, port: int, sql: str) -> str:
    with socket.create_connection((host, port)) as s:
        body = sql.encode("utf-8")
        s.sendall(struct.pack("!I", len(body)) + body)
        (n,) = struct.unpack("!I", _readn(s, 4))
        return _readn(s, n).decode("utf-8")

def _readn(s: socket.socket, n: int) -> bytes:
    buf = bytearray()
    while len(buf) < n:
        chunk = s.recv(n - len(buf))
        if not chunk:
            raise ConnectionError("short read")
        buf.extend(chunk)
    return bytes(buf)

print(query("127.0.0.1", 7878, "SELECT 1+1"))
```

## Connection lifecycle

- The server creates a fresh `Session` per accepted connection. Sessions don't share state — there are no global session variables.
- A connection lives as long as the underlying TCP socket. If the client disconnects mid-query, the server's read loop returns and the goroutine exits cleanly.
- There is no `QUIT` message; just close the socket.

## Limits and caveats

- **No authentication**. Do not expose this port on an untrusted network. See [SECURITY.md](../SECURITY.md).
- **No TLS**. Terminate TLS at a sidecar or proxy.
- **No backpressure**. The server reads and writes without any window negotiation. If you need rate limiting, wrap the listener.
- **Result formatting is text**. Floating-point precision in results is whatever Go's `strconv.FormatFloat(x, 'f', -1, 64)` produces. If you need exact bit-for-bit floats, embed gohana as a library and use the `*Result` API.
