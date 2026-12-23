package executor

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

type Kind string

const (
	KindCmdRun        Kind = "CMD_RUN"
	KindPkgInstall    Kind = "PKG_INSTALL"
	KindFileWrite     Kind = "FILE_WRITE"
	KindServiceEnable Kind = "SERVICE_ENABLE"
	KindServiceStart  Kind = "SERVICE_START"
	KindHealthcheck   Kind = "HEALTHCHECK"
	KindMount         Kind = "MOUNT"
)

type Operation struct {
	ID       string
	Kind     Kind
	Origin   string
	Argv     []string
	Stdin    string
	Env      []string
	ReadOnly bool
}

func (o Operation) Hash() string {
	h := sha256.New()
	h.Write([]byte(string(o.Kind)))
	h.Write([]byte{0})
	h.Write([]byte(strings.Join(o.Argv, "\x00")))
	h.Write([]byte{0})
	h.Write([]byte(o.Stdin))
	sum := h.Sum(nil)
	return hex.EncodeToString(sum)
}
