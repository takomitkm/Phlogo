// Package domain contains the normalized proxy-node model and identity fingerprint.
// This is a Go port of the Rust `crates/domain` design; the model is intentionally a
// proxy-adapter model, not the future Path model (Node is not renamed).
package domain

import "github.com/google/uuid"

// CredentialKind identifies which credential variant is populated.
type CredentialKind string

const (
	CredentialNone             CredentialKind = ""
	CredentialUUID             CredentialKind = "uuid"
	CredentialPassword         CredentialKind = "password"
	CredentialUsernamePassword CredentialKind = "username_password"
	CredentialPrivateKey       CredentialKind = "private_key"
	CredentialPSK              CredentialKind = "psk"
	CredentialKey              CredentialKind = "key"
	CredentialTUIC             CredentialKind = "tuic"
)

// Credential is the primary credential per protocol (mirrors the Rust Credential enum).
// Only the fields relevant to Kind are meaningful; the others are zero values.
type Credential struct {
	Kind       CredentialKind
	UUID       string
	Password   string
	Username   string
	PrivateKey string
	PSK        string
	Key        string
}

// Transport is the transport-layer settings that affect connection identity.
type Transport struct {
	Kind        string
	Path        *string
	Host        *string
	ServiceName *string
}

// TLSSettings is the TLS-ish settings that affect connection identity.
type TLSSettings struct {
	Enabled bool
	SNI     *string
	ALPN    []string
	Reality *string
}

// SourceContext records which source / fetch run produced a node (display/tracking only,
// NOT identity).
type SourceContext struct {
	SourceID   uuid.UUID
	FetchRunID uuid.UUID
}

// NormalizedNode is the normalized proxy-node model. Identity fields are Protocol,
// Server, Port, Credentials, Transport, TLS and NetworkOptions; DisplayName,
// SourceContext and RawConfigReference are display/source metadata.
type NormalizedNode struct {
	// identity fields
	Protocol       string
	Server         string
	Port           uint16
	Credentials    Credential
	Transport      *Transport
	TLS            *TLSSettings
	NetworkOptions map[string]any

	// display / source tracking (NOT identity)
	DisplayName        *string
	SourceContext      SourceContext
	RawConfigReference string

	// filled by the fingerprint step; empty/0 means unset
	IdentityHash       string
	FingerprintVersion uint8
}
