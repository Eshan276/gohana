package wire

// Length-prefixed framing: each message is a 4-byte big-endian length followed
// by exactly that many UTF-8 bytes. Both directions use the same framing —
// client sends SQL, server replies with formatted text (which includes any
// trailing newlines from the result formatter).
//
// Trivial protocol; trivial server. The point is to demonstrate that gohana
// can be queried by external clients, not to ship a production wire protocol.

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"

	"gohana/internal/catalog"
	"gohana/internal/session"
)

const maxFrame = 16 * 1024 * 1024 // 16 MiB

func Serve(addr string, cat *catalog.Catalog) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	fmt.Printf("gohana TCP server listening on %s\n", addr)
	for {
		c, err := ln.Accept()
		if err != nil {
			return err
		}
		go handleConn(c, cat)
	}
}

func handleConn(c net.Conn, cat *catalog.Catalog) {
	defer c.Close()
	sess := session.New(cat)
	for {
		sql, err := readFrame(c)
		if err != nil {
			return
		}
		out, err := sess.Execute(sql)
		if err != nil {
			out = "ERROR: " + err.Error() + "\n"
		}
		if err := writeFrame(c, out); err != nil {
			return
		}
	}
}

func readFrame(r io.Reader) (string, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return "", err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n > maxFrame {
		return "", fmt.Errorf("frame too large: %d", n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", err
	}
	return string(buf), nil
}

func writeFrame(w io.Writer, s string) error {
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(s)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := io.WriteString(w, s)
	return err
}

// ----- Client (used for the smoke test and benchmarks) -----

type Client struct{ c net.Conn }

func Dial(addr string) (*Client, error) {
	c, err := net.Dial("tcp", addr)
	if err != nil {
		return nil, err
	}
	return &Client{c: c}, nil
}

func (cl *Client) Close() error { return cl.c.Close() }

func (cl *Client) Query(sql string) (string, error) {
	if err := writeFrame(cl.c, sql); err != nil {
		return "", err
	}
	return readFrame(cl.c)
}
