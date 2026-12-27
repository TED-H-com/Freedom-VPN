package dnsrelay

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/netutil"
)

// The applier sends a single IN A question. Keep DNS out of the admin
// listener and reject unrelated protocols, updates and extra records.
// Only send a freshly serialized question to the resolver, never the
// original HTTP request body. Require the exact canonical wire format.
func canonicalQuestion(b []byte) []byte {
	if len(b) < 17 || len(b) > questionLimit || !bytes.Equal(b[4:12], []byte{0, 1, 0, 0, 0, 0, 0, 0}) {
		return nil
	}
	var p dnsmessage.Parser
	h, err := p.Start(b)
	if err != nil || h.Response || h.OpCode != 0 {
		return nil
	}
	q, err := p.Question()
	if err != nil || q.Type != dnsmessage.TypeA || q.Class != dnsmessage.ClassINET {
		return nil
	}
	packed, err := (&dnsmessage.Message{Header: h, Questions: []dnsmessage.Question{q}}).Pack()
	if err != nil || !bytes.Equal(packed, b) {
		return nil
	}
	return packed
}

func frame(data []byte) []byte {
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(data))), data...)
}

func readFrame(c net.Conn, limit int) []byte {
	var header [2]byte
	if _, err := io.ReadFull(c, header[:]); err != nil {
		return nil
	}
	size := int(binary.BigEndian.Uint16(header[:]))
	if size == 0 || size > limit {
		return nil
	}
	b := make([]byte, size)
	if _, err := io.ReadFull(c, b); err != nil {
		return nil
	}
	return b
}

func (r *Relay) resolve(ctx context.Context, network string, q []byte) []byte {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var d net.Dialer
	conn, err := d.DialContext(ctx, network, r.dns)
	if err != nil {
		return nil
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	packet := q
	if network == "tcp" {
		packet = frame(q)
	}
	if _, err := conn.Write(packet); err != nil {
		return nil
	}
	var b []byte
	if network == "tcp" {
		b = readFrame(conn, wireLimit)
	} else {
		b = make([]byte, wireLimit)
		n, err := conn.Read(b)
		if err != nil {
			return nil
		}
		b = b[:n]
	}
	// Bind the reply to this probe before handing it to the applier.
	var p dnsmessage.Parser
	h, err := p.Start(b)
	if err != nil || !h.Response || h.OpCode != 0 || h.ID != binary.BigEndian.Uint16(q[:2]) || binary.BigEndian.Uint16(b[4:6]) != 1 {
		return nil
	}
	question, err := p.Question()
	if err != nil || len(b) < len(q) || !bytes.Equal(b[12:len(q)], q[12:]) || question.Type != dnsmessage.TypeA {
		return nil
	}
	return b
}

func (r *Relay) probe(ctx context.Context, network string, q []byte) []byte {
	q = canonicalQuestion(q)
	if q == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	status, b := r.exchange(ctx, "POST", "/dns/"+network, "", dnsType, q, wireLimit)
	if status != 200 || len(b) < 12 || b[2]&0x80 == 0 || !bytes.Equal(b[:2], q[:2]) {
		return nil
	}
	return b
}

func (r *Relay) serveTCP(ctx context.Context, listener net.Listener) {
	l := netutil.LimitListener(peerListener{Listener: listener}, 16)
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(4 * time.Second))
			if data := r.probe(ctx, "tcp", readFrame(c, questionLimit)); data != nil {
				_, _ = c.Write(frame(data))
			}
		}()
	}
}

func (r *Relay) serveUDP(ctx context.Context, c net.PacketConn) {
	slots := make(chan struct{}, 16)
	var buf [questionLimit + 1]byte
	for {
		n, addr, err := c.ReadFrom(buf[:])
		if err != nil {
			return
		}
		if n >= len(buf) || !addr.(*net.UDPAddr).IP.IsLoopback() {
			continue
		}
		select {
		case slots <- struct{}{}:
			query := bytes.Clone(buf[:n])
			go func() {
				defer func() { <-slots }()
				if data := r.probe(ctx, "udp", query); data != nil {
					_, _ = c.WriteTo(data, addr)
				}
			}()
		default: // Drop excess work. Never invent an answer.
		}
	}
}
