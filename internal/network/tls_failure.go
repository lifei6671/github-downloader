package network

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
)

// TLSFailure is safe to persist. Never expose a peer's certificate, socket
// addresses or proxy credentials through a proxy error.
type TLSFailure string

const (
	TLSTimeout     TLSFailure = "tls_handshake_timeout"
	TLSInterrupted TLSFailure = "tls_handshake_interrupted"
	TLSHostname    TLSFailure = "tls_hostname_mismatch"
	TLSValidity    TLSFailure = "tls_certificate_time"
	TLSAuthority   TLSFailure = "tls_unknown_authority"
	TLSCertificate TLSFailure = "tls_certificate_invalid"
	TLSProtocol    TLSFailure = "tls_protocol_error"
	TLSHandshake   TLSFailure = "tls_handshake_failed"
)

func (f TLSFailure) Error() string { return string(f) }

// Only classify generic timeouts and I/O errors inside the handshake phase.
func handshakeFailure(err error) TLSFailure {
	var name x509.HostnameError
	var invalid x509.CertificateInvalidError
	var issuer x509.UnknownAuthorityError
	var cert *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var transport net.Error
	switch {
	case errors.As(err, &name):
		return TLSHostname
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return TLSValidity
	case errors.As(err, &issuer):
		return TLSAuthority
	case errors.As(err, &cert), errors.As(err, &invalid):
		return TLSCertificate
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &transport) && transport.Timeout():
		return TLSTimeout
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.ErrClosedPipe),
		errors.Is(err, socketReset), errors.Is(err, socketPipe), errors.Is(err, net.ErrClosed):
		return TLSInterrupted
	case errors.As(err, &record):
		return TLSProtocol
	default:
		return TLSHandshake
	}
}

func TLSReason(err error) TLSFailure {
	var reason TLSFailure
	if errors.As(err, &reason) {
		return reason
	}
	var cert *tls.CertificateVerificationError
	if errors.As(err, &cert) {
		return handshakeFailure(err)
	}
	return emptyString
}
