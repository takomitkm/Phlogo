package domain

import "testing"

func FuzzComputeIdentity(f *testing.F) {
	f.Add("trojan", "a.example", uint16(443), "key")
	f.Add("vmess", "2001:db8::1", uint16(8443), "")
	f.Fuzz(func(t *testing.T, protocol, host string, port uint16, key string) {
		desc := NodeDescriptor{
			IdentityKey: key,
			Protocol:    Protocol(protocol),
			Endpoint:    Endpoint{Host: host, Port: port},
			Attributes:  map[string]string{"k": key},
		}
		identity, err := ComputeIdentity(desc)
		if err != nil {
			return
		}
		if !identity.Valid() || len(identity.Hash) != 32 {
			t.Fatalf("invalid identity: %+v", identity)
		}
	})
}
