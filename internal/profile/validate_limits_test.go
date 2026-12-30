package profile

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// These profiles were accepted and then read wrongly or never.
func TestValidateRejectsUnreadableFields(t *testing.T) {
	t.Parallel()
	p := &Profile{
		Transport: TransportModbus,
		Modbus:    &ModbusOptions{Function: "input"},
		Read:      &ReadOptions{Mode: ReadDirect},
		Blocks: map[string]Block{"g": {Role: RoleGrid, Channels: map[string]Channel{
			"high":  {Field: Field{Addr: Addrs{70000}, Type: "u16"}},
			"end":   {Field: Field{Addr: Addrs{65535}, Type: "u32"}},
			"list":  {Field: Field{Addr: Addrs{1, 2}, Type: "u16"}},
			"sum":   {Sum: []string{"$.a"}},
			"twice": {Product: []string{"g.twice", "g.high"}},
		}}},
		Status: map[string]Status{
			"text":  {Field: Field{Addr: Addrs{3}, Type: "string", Length: 1}, Level: LevelOK},
			"empty": {Field: Field{Addr: Addrs{4}, Type: "u16"}, NonEmpty: LevelFault},
			"wide": {
				Field: Field{Addr: Addrs{5, 6, 7, 8}, Type: "bitfield"}, Level: LevelFault,
			},
		},
	}
	got := strings.Join(Validate(p), "\n")
	for _, want := range []string{
		"channels.high.addr: 70000 is not", "channels.end.addr: 65535 is not",
		"channels.list.addr: a list", "channels.sum.sum: is for http",
		`channels.twice.product: "g.twice" is a product`, "status.text.type",
		"status.empty.nonempty", "status.wide.addr: a list",
	} {
		assert.Contains(t, got, want)
	}
	h := &Profile{Transport: TransportHTTP, HTTP: &HTTPOptions{
		Endpoints: []Endpoint{{ID: "a", URL: "//other/x"}},
	}}
	assert.Contains(t, strings.Join(Validate(h), "\n"), "url: must start with / (not //)")
}

// An energy channel without a counter was accepted, and its energy was never stored.
func TestEnergyChannelNeedsACounter(t *testing.T) {
	t.Parallel()
	const want = "energy channels need lifetime or daily_reset"
	for name, tc := range map[string]struct {
		channel Channel
		bad     bool
	}{
		"none":     {Channel{Unit: "kWh"}, true},
		"lifetime": {Channel{Unit: "kWh", Counter: CounterLifetime}, false},
		"share":    {Channel{Derive: "share"}, false},
	} {
		p := &Profile{Blocks: map[string]Block{"g": {
			Channels: map[string]Channel{"energy_in": tc.channel},
		}}}
		got := strings.Join(Validate(p), "\n")
		assert.Equal(t, tc.bad, strings.Contains(got, want), name)
	}
}
