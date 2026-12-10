package netmacro

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/takomitkm/PhlogoGnosis/measurement"
)

// STUN message constants (RFC 8489 / RFC 5780).
const (
	stunHeaderLen          = 20
	stunMagicCookie        = 0x2112A442
	stunTypeBindingRequest = 0x0001
	stunTypeBindingSuccess = 0x0101
	stunAttrMapped         = 0x0001
	stunAttrChangeReq      = 0x0003
	stunAttrXORMapped      = 0x0020

	stunChangeIP   = 0x04
	stunChangePort = 0x02
)

// NATMappingBehavior is the RFC 5780 mapping behavior classification.
type NATMappingBehavior string

const (
	MappingEndpointIndependent  NATMappingBehavior = "endpoint_independent"
	MappingAddressDependent     NATMappingBehavior = "address_dependent"
	MappingAddressPortDependent NATMappingBehavior = "address_and_port_dependent"
	MappingUnknown              NATMappingBehavior = "unknown"
)

// NATFilteringBehavior is the RFC 5780 filtering behavior classification.
type NATFilteringBehavior string

const (
	FilteringEndpointIndependent  NATFilteringBehavior = "endpoint_independent"
	FilteringAddressDependent     NATFilteringBehavior = "address_dependent"
	FilteringAddressPortDependent NATFilteringBehavior = "address_and_port_dependent"
	FilteringUnknown              NATFilteringBehavior = "unknown"
)

// NATType is the derived NAT type. It is only reported when both mapping and
// filtering behaviors were actually measured.
type NATType string

const (
	NATFullCone           NATType = "full_cone"
	NATRestrictedCone     NATType = "restricted_cone"
	NATPortRestrictedCone NATType = "port_restricted_cone"
	NATSymmetric          NATType = "symmetric"
	NATUnknown            NATType = "unknown"
)

// NATAddressFamily is the address family of the observed mapped address.
type NATAddressFamily string

const (
	NATFamilyIPv4    NATAddressFamily = "ipv4"
	NATFamilyIPv6    NATAddressFamily = "ipv6"
	NATFamilyUnknown NATAddressFamily = "unknown"
)

// IPv6NATClass separates "no NAT" from NAT66 on IPv6 paths. It is only derived
// when the alternate-endpoint probes succeeded and the local source address is
// known; otherwise it stays unknown (the ROADMAP hard constraint: no alternate
// endpoint must mean unknown, never a guess).
type IPv6NATClass string

const (
	IPv6NoNAT          IPv6NATClass = "no_nat"
	IPv6NAT66          IPv6NATClass = "nat66"
	IPv6NATClassUnknown IPv6NATClass = "unknown"
)

// STUNResult is the outcome of the STUN/NAT probes.
type STUNResult struct {
	BindingOK              bool
	Mapped                 *net.UDPAddr
	AltMapped              *net.UDPAddr
	Mapping                NATMappingBehavior
	Filtering              NATFilteringBehavior
	ChangeRequestSupported bool
	NATType                NATType
	Family                 NATAddressFamily
	IPv6NATClass           IPv6NATClass
	UnknownReason          string
}

func randomTxID() [12]byte {
	var txid [12]byte
	if _, err := rand.Read(txid[:]); err != nil {
		// crypto/rand failure is unrecoverable for a measurement; use a time-based
		// fallback so the probe still runs and the transaction id stays unique.
		binary.BigEndian.PutUint64(txid[4:], uint64(time.Now().UnixNano()))
	}
	return txid
}

func stunBindingRequest(txid [12]byte) []byte {
	return buildSTUNRequest(txid, false, false)
}

func buildSTUNRequest(txid [12]byte, changeIP, changePort bool) []byte {
	flags := byte(0)
	if changeIP {
		flags |= stunChangeIP
	}
	if changePort {
		flags |= stunChangePort
	}
	attrLen := 0
	if flags != 0 {
		attrLen = 8 // 4-byte header + 4-byte value
	}
	msg := make([]byte, stunHeaderLen+attrLen)
	binary.BigEndian.PutUint16(msg[0:2], stunTypeBindingRequest)
	binary.BigEndian.PutUint16(msg[2:4], uint16(attrLen))
	binary.BigEndian.PutUint32(msg[4:8], stunMagicCookie)
	copy(msg[8:20], txid[:])
	if flags != 0 {
		binary.BigEndian.PutUint16(msg[20:22], stunAttrChangeReq)
		binary.BigEndian.PutUint16(msg[22:24], 4)
		msg[27] = flags
	}
	return msg
}

func parseSTUNBindingSuccess(b []byte) (bool, error) {
	if len(b) < stunHeaderLen {
		return false, errors.New("stun: short message")
	}
	if binary.BigEndian.Uint16(b[0:2]) != stunTypeBindingSuccess {
		return false, errors.New("stun: not a binding success response")
	}
	if binary.BigEndian.Uint32(b[4:8]) != stunMagicCookie {
		return false, errors.New("stun: bad magic cookie")
	}
	return true, nil
}

func stunTxID(b []byte) ([12]byte, error) {
	var txid [12]byte
	if len(b) < stunHeaderLen {
		return txid, errors.New("stun: short message")
	}
	copy(txid[:], b[8:20])
	return txid, nil
}

func stunMappedAddress(b []byte) (net.Addr, error) {
	if len(b) < stunHeaderLen {
		return nil, errors.New("stun: short message")
	}
	length := int(binary.BigEndian.Uint16(b[2:4]))
	end := stunHeaderLen + length
	if end > len(b) {
		end = len(b)
	}
	for pos := stunHeaderLen; pos+4 <= end; {
		attrType := int(binary.BigEndian.Uint16(b[pos : pos+2]))
		attrLen := int(binary.BigEndian.Uint16(b[pos+2 : pos+4]))
		if pos+4+attrLen > len(b) {
			break
		}
		body := b[pos+4 : pos+4+attrLen]
		switch attrType {
		case stunAttrXORMapped:
			if addr, err := decodeSTUNAddress(body, true, b[8:20]); err == nil {
				return addr, nil
			}
		case stunAttrMapped:
			if addr, err := decodeSTUNAddress(body, false, nil); err == nil {
				return addr, nil
			}
		}
		pos += 4 + attrLen
		if rem := attrLen % 4; rem != 0 {
			pos += 4 - rem
		}
	}
	return nil, errors.New("stun: no mapped address attribute")
}

func decodeSTUNAddress(body []byte, xor bool, txid []byte) (net.Addr, error) {
	if len(body) < 8 {
		return nil, errors.New("stun: short mapped address")
	}
	family := body[1]
	port := int(binary.BigEndian.Uint16(body[2:4]))
	var ip net.IP
	switch family {
	case 0x01:
		ip = net.IP(append([]byte(nil), body[4:8]...))
		if xor {
			port ^= 0x2112
			magic := []byte{0x21, 0x12, 0xA4, 0x42}
			for i := range ip {
				ip[i] ^= magic[i]
			}
		}
	case 0x02:
		if len(body) < 20 {
			return nil, errors.New("stun: short ipv6 mapped address")
		}
		ip = net.IP(append([]byte(nil), body[4:20]...))
		if xor {
			port ^= 0x2112
			magic := make([]byte, 16)
			binary.BigEndian.PutUint32(magic[0:4], stunMagicCookie)
			copy(magic[4:16], txid)
			for i := range ip {
				ip[i] ^= magic[i]
			}
		}
	default:
		return nil, fmt.Errorf("stun: unknown address family 0x%02x", family)
	}
	return &net.UDPAddr{IP: ip, Port: port}, nil
}

// applySTUNResponse fills binding/mapped-address values from a STUN response.
func applySTUNResponse(out measurement.MacroOutput, buf []byte) {
	if ok, _ := parseSTUNBindingSuccess(buf); !ok {
		return
	}
	out.Values["stun.binding_success"] = true
	if mapped, err := stunMappedAddress(buf); err == nil {
		if addr, ok := mapped.(*net.UDPAddr); ok {
			out.Values["stun.mapped_addr"] = addr.String()
		}
	}
}

// stunExchange performs one STUN transaction on an unconnected socket and
// returns the mapped address plus the actual response source.
func stunExchange(ctx context.Context, conn net.PacketConn, server string, timeout time.Duration, changeIP, changePort bool) (*net.UDPAddr, net.Addr, error) {
	serverAddr, err := net.ResolveUDPAddr("udp", server)
	if err != nil {
		return nil, nil, err
	}
	txid := randomTxID()
	request := buildSTUNRequest(txid, changeIP, changePort)
	if _, err := conn.WriteTo(request, serverAddr); err != nil {
		return nil, nil, err
	}
	buf := make([]byte, 2048)
	deadline := time.Now().Add(timeout)
	for {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		_ = conn.SetReadDeadline(deadline)
		n, from, err := conn.ReadFrom(buf)
		if err != nil {
			return nil, nil, err
		}
		if ok, _ := parseSTUNBindingSuccess(buf[:n]); !ok {
			continue
		}
		got, err := stunTxID(buf[:n])
		if err != nil || got != txid {
			continue
		}
		mapped, err := stunMappedAddress(buf[:n])
		if err != nil {
			return nil, from, err
		}
		addr, _ := mapped.(*net.UDPAddr)
		return addr, from, nil
	}
}

// udpSTUNNAT runs binding, mapping and filtering tests. It never guesses a NAT
// type: insufficient conditions produce NATUnknown with an explicit reason.
func udpSTUNNAT(ctx context.Context, in measurement.MacroInput, primary, alt string, out measurement.MacroOutput) (measurement.MacroOutput, error) {
	if in.DialPacket == nil {
		out.Errors["stun"] = "netmacro: NAT classification requires an unconnected packet socket; this path only provides a connected dialer"
		out.Values["stun.binding_success"] = false
		return out, nil
	}
	conn, err := in.DialPacket(ctx)
	if err != nil {
		out.Errors["stun.connect"] = err.Error()
		out.Values["stun.binding_success"] = false
		return out, nil
	}
	defer conn.Close()
	timeout := time.Duration(intFrom(in.Params, "stun_timeout_ms", 800)) * time.Millisecond
	if timeout <= 0 {
		timeout = 800 * time.Millisecond
	}
	res := STUNResult{BindingOK: false, Mapping: MappingUnknown, Filtering: FilteringUnknown, NATType: NATUnknown, Family: NATFamilyUnknown, IPv6NATClass: IPv6NATClassUnknown}
	primaryAddr, _ := net.ResolveUDPAddr("udp", primary)

	// Test I: basic binding.
	m1, _, err := stunExchange(ctx, conn, primary, timeout, false, false)
	if err != nil {
		out.Values["stun.binding_success"] = false
		out.Errors["stun"] = err.Error()
		return out, nil
	}
	res.BindingOK = true
	res.Mapped = m1
	res.Family = addressFamily(m1)
	out.Values["stun.binding_success"] = true
	out.Values["stun.mapped_addr"] = m1.String()
	out.Values["stun.ip_family"] = string(res.Family)

	// Test II: binding to the alternate address.
	var m2 *net.UDPAddr
	if alt != "" {
		m2, _, err = stunExchange(ctx, conn, alt, timeout, false, false)
		if err != nil {
			res.UnknownReason = "alternate STUN endpoint unreachable: " + err.Error()
		} else {
			res.AltMapped = m2
			out.Values["stun.alt_mapped_addr"] = m2.String()
			res.Mapping = classifyMapping(m1, m2)
		}
	} else {
		res.UnknownReason = "no alternate STUN endpoint configured"
	}

	// IPv6 NAT class: compare both mapped addresses with the local source
	// address. Only an explicit equality/inequality is evidence; an unknown
	// local address or a missing alternate endpoint keeps this unknown.
	if res.Family == NATFamilyIPv6 {
		res.IPv6NATClass = classifyIPv6NAT(localUDPAddr(conn, primary), m1, m2, alt != "")
		out.Values["stun.ipv6_nat_class"] = string(res.IPv6NATClass)
	}

	// Tests III/IV: filtering behavior using CHANGE-REQUEST.
	var filteringUnknown string
	if alt != "" {
		res.ChangeRequestSupported = true
		_, fromIII, errIII := stunExchange(ctx, conn, primary, timeout, true, true)
		switch {
		case errIII == nil && fromIII != nil && !sameUDPAddr(fromIII, primaryAddr):
			res.Filtering = FilteringEndpointIndependent
		case errIII == nil && fromIII != nil:
			// The server answered from the primary address, so it ignored the
			// change request; filtering cannot be classified.
			res.ChangeRequestSupported = false
			filteringUnknown = "STUN server ignored CHANGE-REQUEST; filtering behavior cannot be determined"
		default:
			_, fromIV, errIV := stunExchange(ctx, conn, primary, timeout, false, true)
			if errIV == nil && fromIV != nil && !sameUDPAddr(fromIV, primaryAddr) {
				res.Filtering = FilteringAddressDependent
			} else {
				res.Filtering = FilteringAddressPortDependent
			}
		}
	} else {
		filteringUnknown = "no alternate STUN endpoint configured"
	}
	if res.Mapping != MappingUnknown && res.Filtering != FilteringUnknown {
		res.NATType = classifyNAT(res.Mapping, res.Filtering)
	} else {
		switch {
		case filteringUnknown != "" && res.UnknownReason == "":
			res.UnknownReason = filteringUnknown
		case filteringUnknown != "" && res.UnknownReason != "":
			res.UnknownReason += "; " + filteringUnknown
		}
	}
	out.Values["stun.mapping_behavior"] = string(res.Mapping)
	out.Values["stun.filtering_behavior"] = string(res.Filtering)
	out.Values["stun.change_request_supported"] = res.ChangeRequestSupported
	out.Values["stun.nat_type"] = string(res.NATType)
	if res.NATType == NATUnknown {
		out.Values["stun.nat_unknown_reason"] = res.UnknownReason
		if out.Values["stun.nat_unknown_reason"] == "" {
			out.Values["stun.nat_unknown_reason"] = "measurement conditions insufficient"
		}
	}
	return out, nil
}

func classifyMapping(m1, m2 *net.UDPAddr) NATMappingBehavior {
	if m1 == nil || m2 == nil {
		return MappingUnknown
	}
	if (m1.IP.To4() != nil) != (m2.IP.To4() != nil) {
		return MappingUnknown
	}
	if m1.Port == m2.Port && m1.IP.Equal(m2.IP) {
		return MappingEndpointIndependent
	}
	if m1.IP.Equal(m2.IP) {
		return MappingAddressDependent
	}
	return MappingAddressPortDependent
}

// addressFamily reports the family of a mapped STUN address.
func addressFamily(addr *net.UDPAddr) NATAddressFamily {
	if addr == nil || addr.IP == nil {
		return NATFamilyUnknown
	}
	if addr.IP.To4() != nil {
		return NATFamilyIPv4
	}
	return NATFamilyIPv6
}

// localSourceAddr resolves the local source address that the kernel would use
// toward the STUN server. It never sends traffic. A wildcard/unavailable source
// yields nil so callers keep the result unknown instead of guessing.
func localSourceAddr(server string) *net.UDPAddr {
	addr, err := net.ResolveUDPAddr("udp", server)
	if err != nil || addr == nil || addr.IP == nil || addr.IP.IsUnspecified() {
		return nil
	}
	conn, err := net.DialUDP("udp", nil, addr)
	if err != nil {
		return nil
	}
	defer conn.Close()
	local, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || local == nil || local.IP == nil || local.IP.IsUnspecified() {
		return nil
	}
	return local
}

// localUDPAddr returns the local source address of the probing socket. A socket
// bound to a wildcard address only knows its port; the source IP is taken from a
// route lookup (no traffic is sent). If either half is unknown the result is nil.
func localUDPAddr(conn net.PacketConn, server string) *net.UDPAddr {
	local, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || local == nil {
		return nil
	}
	if local.IP != nil && !local.IP.IsUnspecified() {
		return local
	}
	probe := localSourceAddr(server)
	if probe == nil {
		return nil
	}
	return &net.UDPAddr{IP: probe.IP, Port: local.Port, Zone: local.Zone}
}

// classifyIPv6NAT distinguishes no NAT (both mapped addresses equal the local
// source) from NAT66 (either probe observed a translated address). Without an
// alternate endpoint or without a known local address the class is unknown.
func classifyIPv6NAT(local, m1, m2 *net.UDPAddr, hasAlt bool) IPv6NATClass {
	if !hasAlt || local == nil || local.IP.To4() != nil || m1 == nil || m2 == nil {
		return IPv6NATClassUnknown
	}
	if sameUDPAddr(local, m1) && sameUDPAddr(local, m2) {
		return IPv6NoNAT
	}
	if !sameUDPAddr(local, m1) || !sameUDPAddr(local, m2) {
		return IPv6NAT66
	}
	return IPv6NATClassUnknown
}

func classifyNAT(mapping NATMappingBehavior, filtering NATFilteringBehavior) NATType {
	switch mapping {
	case MappingAddressDependent, MappingAddressPortDependent:
		return NATSymmetric
	case MappingEndpointIndependent:
		switch filtering {
		case FilteringEndpointIndependent:
			return NATFullCone
		case FilteringAddressDependent:
			return NATRestrictedCone
		case FilteringAddressPortDependent:
			return NATPortRestrictedCone
		}
	}
	return NATUnknown
}

func sameUDPAddr(a net.Addr, b *net.UDPAddr) bool {
	if a == nil || b == nil {
		return false
	}
	ua, ok := a.(*net.UDPAddr)
	if !ok {
		return false
	}
	return ua.Port == b.Port && ua.IP.Equal(b.IP)
}
