package dnspolicy

import (
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// dnsWireSeeds are well-formed responses of every record type the parser
// reads, plus a negative answer whose authority section carries an SOA.
func dnsWireSeeds(t testing.TB) [][]byte {
	t.Helper()
	name := dnsmessage.MustNewName("example.com.")
	target := dnsmessage.MustNewName("svc.example.com.")
	hdr := dnsmessage.ResourceHeader{Name: name, Class: dnsmessage.ClassINET, TTL: 60}
	soa := dnsmessage.SOAResource{NS: name, MBox: name, Serial: 1, Refresh: 60, Retry: 60, Expire: 60, MinTTL: 5}
	build := func(rcode dnsmessage.RCode, answers func(*dnsmessage.Builder) error, authority bool) []byte {
		b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: 7, Response: true, RCode: rcode})
		b.EnableCompression()
		must := func(err error) {
			if err != nil {
				t.Fatal(err)
			}
		}
		must(b.StartQuestions())
		must(b.Question(dnsmessage.Question{Name: name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}))
		must(b.StartAnswers())
		if answers != nil {
			must(answers(&b))
		}
		if authority {
			must(b.StartAuthorities())
			must(b.SOAResource(hdr, soa))
			must(b.NSResource(hdr, dnsmessage.NSResource{NS: target}))
		}
		msg, err := b.Finish()
		must(err)
		return msg
	}
	return [][]byte{
		build(dnsmessage.RCodeSuccess, func(b *dnsmessage.Builder) error {
			return b.AResource(hdr, dnsmessage.AResource{A: [4]byte{192, 0, 2, 1}})
		}, false),
		build(dnsmessage.RCodeSuccess, func(b *dnsmessage.Builder) error {
			if err := b.CNAMEResource(hdr, dnsmessage.CNAMEResource{CNAME: target}); err != nil {
				return err
			}
			if err := b.AAAAResource(hdr, dnsmessage.AAAAResource{AAAA: [16]byte{0x20, 0x01, 0x0d, 0xb8, 15: 1}}); err != nil {
				return err
			}
			return b.TXTResource(hdr, dnsmessage.TXTResource{TXT: []string{"a", "b"}})
		}, false),
		build(dnsmessage.RCodeSuccess, func(b *dnsmessage.Builder) error {
			return b.HTTPSResource(hdr, dnsmessage.HTTPSResource{SVCBResource: dnsmessage.SVCBResource{Priority: 1, Target: target}})
		}, false),
		build(dnsmessage.RCodeNameError, nil, true),
	}
}

// FuzzDNS02_WireResponseParserReturns feeds the parser the bytes a resolver
// could send. It must return, without panicking, for every input; a response
// it accepts matches the wire header and holds no more answers than its bytes
// can carry (a record takes at least eleven bytes).
func FuzzDNS02_WireResponseParserReturns(f *testing.F) {
	for _, seed := range dnsWireSeeds(f) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, wire []byte) {
		resp, err := parseWithin(t, wire, 5*time.Second)
		if err != nil {
			return
		}
		var p dnsmessage.Parser
		hdr, err := p.Start(wire)
		if err != nil {
			t.Fatalf("accepted a response whose header does not parse: %v", err)
		}
		if resp.ID != hdr.ID || resp.RCode != hdr.RCode {
			t.Fatalf("response header %d/%v, wire header %d/%v", resp.ID, resp.RCode, hdr.ID, hdr.RCode)
		}
		if n := len(resp.Answers); n > len(wire)/11 {
			t.Fatalf("%d answers from %d bytes", n, len(wire))
		}
	})
}

// TestDNS02_TruncatedAuthorityRecordEndsTheAuthoritySection is the input the
// fuzz target found: an authority record whose data runs past the end of the
// message. The parser read the same record header again and again and never
// returned. The record now ends the authority section, so the answer keeps an
// SOA read before it and reports none when the SOA itself is cut short.
func TestDNS02_TruncatedAuthorityRecordEndsTheAuthoritySection(t *testing.T) {
	negative := dnsWireSeeds(t)[3]
	if resp, err := parseWithin(t, negative, 5*time.Second); err != nil || !resp.HasSOA || resp.AuthorityTTL != 60 || resp.RCode != dnsmessage.RCodeNameError {
		t.Fatalf("well-formed negative answer: %+v, %v", resp, err)
	}
	// The NS record is last; cutting into it leaves the SOA whole.
	if resp, err := parseWithin(t, negative[:len(negative)-2], 5*time.Second); err != nil || !resp.HasSOA || resp.AuthorityTTL != 60 {
		t.Fatalf("negative answer with a cut NS record: %+v, %v", resp, err)
	}
	// Rebuild without the NS record so the SOA is last, then cut into it.
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: 7, Response: true, RCode: dnsmessage.RCodeNameError})
	name := dnsmessage.MustNewName("example.com.")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(b.StartQuestions())
	must(b.Question(dnsmessage.Question{Name: name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}))
	must(b.StartAuthorities())
	must(b.SOAResource(dnsmessage.ResourceHeader{Name: name, Class: dnsmessage.ClassINET, TTL: 60}, dnsmessage.SOAResource{NS: name, MBox: name, Serial: 1, MinTTL: 5}))
	soaLast, err := b.Finish()
	must(err)
	if resp, err := parseWithin(t, soaLast[:len(soaLast)-4], 5*time.Second); err != nil || resp.HasSOA || resp.AuthorityTTL != 0 {
		t.Fatalf("negative answer with a cut SOA record: %+v, %v", resp, err)
	}
}

func parseWithin(t *testing.T, wire []byte, limit time.Duration) (*DNSResponse, error) {
	t.Helper()
	type result struct {
		resp *DNSResponse
		err  error
	}
	done := make(chan result, 1)
	go func() {
		resp, err := parseDNSWireResponse(wire, "192.0.2.53:53")
		done <- result{resp, err}
	}()
	select {
	case r := <-done:
		return r.resp, r.err
	case <-time.After(limit):
		t.Fatalf("parseDNSWireResponse did not return within %v for %x", limit, wire)
		return nil, nil
	}
}
