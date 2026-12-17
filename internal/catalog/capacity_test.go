package catalog

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

const (
	capacityName = "app-%d"
	paddedByte   = ' '
	capacityLog  = "packages=%d bytes=%d warning=%t rejected=%t"
	nestedHeader = `{"future":`
	nestedClose  = "]"
	nestedTail   = `,"schema_version":2,"match_version":1}`
)

func TestDepth(t *testing.T) {
	for _, n := range []int{maxDepth - one, maxDepth} {
		input := nestedHeader + strings.Repeat(deep, n) + strings.Repeat(nestedClose, n) + nestedTail
		e := checkVersion([]byte(input))
		if n == maxDepth && e != ErrInvalid || n < maxDepth && e != ErrVersion {
			t.Fatal(n, e)
		}
	}
}
func TestCapacity(t *testing.T) {
	c, _, _ := example(t)
	p := c.Packages[zero]
	d := c.Display[zero]
	c.Packages = nil
	c.Display = nil
	p.Profiles = nil
	d.Profiles = []Result{}
	for i := one; i <= MaxPackages+one; i++ {
		p.Repository.ID = digits(int64(i))
		p.Repository.Name = fmt.Sprintf(capacityName, i)
		p.ID = Prefix + p.Repository.ID
		d.ID = p.ID
		c.Packages = append(c.Packages, p)
		c.Display = append([]Display{d}, c.Display...)
		if i != MaxPackages && i != MaxPackages+one && i != MaxPackages*warningPercent/percent && i != MaxPackages*warningPercent/percent-one {
			continue
		}
		b := marshal(t, c)
		got, e := Read(bytes.NewReader(b))
		warning := got.Report(b).Warning
		t.Logf(capacityLog, i, len(b), warning, e != nil)
		if (e != nil) != (i > MaxPackages) || e == nil && (warning != (i*percent >= MaxPackages*warningPercent) || got.Display[zero].ID != p.ID) {
			t.Fatal(i, e)
		}
	}
	raw := file(t, minimal)
	boundary := (MaxBytes*warningPercent + percent - one) / percent
	for _, n := range []int{boundary - one, boundary, MaxBytes, MaxBytes + one} {
		b := append(raw, bytes.Repeat([]byte{paddedByte}, n-len(raw))...)
		got, e := Read(bytes.NewReader(b))
		warning := got.Report(b).Warning
		t.Logf(capacityLog, zero, n, warning, e != nil)
		if (e != nil) != (n > MaxBytes) || e == nil && warning != (n >= boundary) {
			t.Fatal(n, e)
		}
	}
}
