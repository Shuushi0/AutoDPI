// Package dohtest answers DNS-over-HTTPS requests in tests, in the wire format
// (RFC 8484) that every provider speaks and nothing else.
package dohtest

import (
	"encoding/base64"
	"net/http"
	"net/netip"

	"golang.org/x/net/dns/dnsmessage"
)

// A answers with address records.
func A(w http.ResponseWriter, r *http.Request, ips ...string) {
	reply(w, r, dnsmessage.RCodeSuccess, func(m *dnsmessage.Message, name dnsmessage.Name) {
		for _, ip := range ips {
			m.Answers = append(m.Answers, dnsmessage.Resource{
				Header: dnsmessage.ResourceHeader{Name: name, Class: dnsmessage.ClassINET, TTL: 60},
				Body:   &dnsmessage.AResource{A: netip.MustParseAddr(ip).As4()},
			})
		}
	})
}

// TXT answers with one text record, which may be in several strings.
func TXT(w http.ResponseWriter, r *http.Request, parts ...string) {
	reply(w, r, dnsmessage.RCodeSuccess, func(m *dnsmessage.Message, name dnsmessage.Name) {
		m.Answers = append(m.Answers, dnsmessage.Resource{
			Header: dnsmessage.ResourceHeader{Name: name, Class: dnsmessage.ClassINET, TTL: 60},
			Body:   &dnsmessage.TXTResource{TXT: parts},
		})
	})
}

// RCode answers with a DNS error code and no records (0: no records of that
// kind).
func RCode(w http.ResponseWriter, r *http.Request, code int) {
	reply(w, r, dnsmessage.RCode(code), func(*dnsmessage.Message, dnsmessage.Name) {})
}

func reply(w http.ResponseWriter, r *http.Request, code dnsmessage.RCode, fill func(*dnsmessage.Message, dnsmessage.Name)) {
	raw, err := base64.RawURLEncoding.DecodeString(r.URL.Query().Get("dns"))
	var q dnsmessage.Message
	if err != nil || len(raw) == 0 || q.Unpack(raw) != nil || len(q.Questions) != 1 || r.Header.Get("Accept") != "application/dns-message" {
		w.WriteHeader(http.StatusBadRequest) // what Quad9, Google and AdGuard do with Cloudflare's JSON dialect
		return
	}
	m := dnsmessage.Message{
		Header:    dnsmessage.Header{ID: q.ID, Response: true, RecursionDesired: true, RecursionAvailable: true, RCode: code},
		Questions: q.Questions,
	}
	fill(&m, q.Questions[0].Name)
	b, err := m.Pack()
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/dns-message")
	_, _ = w.Write(b)
}
