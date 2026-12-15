package downloader

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"os"

	"github.com/lifei6671/github-downloader/internal/network"
)

// A task survives restarts. Keep stable reasons, never a transport's URL,
// a certificate subject, or a local path. Run still returns the original error.
const (
	ReasonFile        = "file_failed"
	ReasonDNS         = "dns_failed"
	ReasonCertificate = "certificate_failed"
	ReasonNetwork     = "network_failed"
	ReasonUnknown     = "download_failed"
)

func taskReason(err error) string {
	var status *network.StatusError
	var dns *net.DNSError
	var certificate *tls.CertificateVerificationError
	var transport net.Error
	var path *os.PathError
	switch {
	case errors.Is(err, network.ErrNoRange):
		return network.ErrNoRange.Error()
	case errors.Is(err, ErrDiskSpace):
		return ErrDiskSpace.Error()
	case errors.Is(err, network.ErrBudget):
		return network.ErrBudget.Error()
	case errors.Is(err, network.ErrSyntheticDNS):
		return network.ErrSyntheticDNS.Error()
	case errors.As(err, &status):
		return status.Error()
	case errors.As(err, &path):
		return ReasonFile
	case errors.As(err, &dns):
		return ReasonDNS
	case errors.As(err, &certificate):
		return ReasonCertificate
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return io.ErrUnexpectedEOF.Error()
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded.Error()
	case errors.As(err, &transport):
		if transport.Timeout() {
			return context.DeadlineExceeded.Error()
		}
		return ReasonNetwork
	}
	switch reason := err.Error(); reason {
	case errMsgSHA256Mismatch, errMsgRangeResponseLengthMismatch, errMsgResourceLengthMismatch, errMsgResourceLengthChanged, errMsgResourceValidatorChanged, errMsgPendingPublicationFileFailedVerification:
		return reason
	}
	return ReasonUnknown
}
