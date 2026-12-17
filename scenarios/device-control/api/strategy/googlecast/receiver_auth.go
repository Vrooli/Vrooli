package googlecast

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

// The Cast TLS certificate is short-lived. Bind each new connection to
// the device key that signed the challenge during the local selection.
// This is key continuity, not a claim of manufacturer attestation.
// https://chromium.googlesource.com/openscreen/+/refs/heads/main/cast/common/channel/proto/cast_channel.proto
const deviceAuthNS = "urn:x-cast:com.google.cast.tp.deviceauth"

var errReceiverProof = errors.New("Cast receiver identity could not be verified")

func receiverProof(conn *tls.Conn) (string, error) {
	peers := conn.ConnectionState().PeerCertificates
	now := time.Now()
	if len(peers) == 0 || now.Before(peers[0].NotBefore) || now.After(peers[0].NotAfter) {
		return "", errReceiverProof
	}
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	// DeviceAuthMessage.challenge with sender_nonce and SHA256.
	challenge := protowire.AppendBytes(protowire.AppendTag(nil, 2, protowire.BytesType), nonce)
	challenge = protowire.AppendVarint(protowire.AppendTag(challenge, 3, protowire.VarintType), 1)
	msg := castMessage{SourceID: "sender-0", DestinationID: "receiver-0", Namespace: deviceAuthNS,
		PayloadBinary: protowire.AppendBytes(protowire.AppendTag(nil, 1, protowire.BytesType), challenge)}
	if err := writeCast(conn, msg); err != nil {
		return "", err
	}
	reply, err := readCast(conn)
	if err != nil {
		return "", err
	}
	if reply.Namespace != deviceAuthNS || reply.SourceID != msg.DestinationID || reply.DestinationID != msg.SourceID {
		return "", errReceiverProof
	}
	return verifiedKey(reply.PayloadBinary, nonce, peers[0].Raw, now)
}

func verifiedKey(payload, nonce, tlsCertificate []byte, now time.Time) (string, error) {
	field, kind, n := protowire.ConsumeTag(payload)
	if n < 0 || field != 2 || kind != protowire.BytesType {
		return "", errReceiverProof
	}
	response, consumed := protowire.ConsumeBytes(payload[n:])
	if consumed < 0 || n+consumed != len(payload) {
		return "", errReceiverProof
	}
	var signature, certificate, echo []byte
	var digest uint64
	// AuthResponse contains the signature, signing certificate, echoed
	// nonce and algorithms. Reject duplicate or incorrectly typed fields.
	var seen uint32
	for len(response) != 0 {
		field, kind, n = protowire.ConsumeTag(response)
		if n < 0 {
			return "", errReceiverProof
		}
		response = response[n:]
		size := protowire.ConsumeFieldValue(field, kind, response)
		if size < 0 {
			return "", errReceiverProof
		}
		if field == 1 || field == 2 || field == 4 || field == 5 || field == 6 {
			bit := uint32(1) << field
			if seen&bit != 0 {
				return "", errReceiverProof
			}
			seen |= bit
			if field == 4 || field == 6 {
				if kind != protowire.VarintType {
					return "", errReceiverProof
				}
				v, _ := protowire.ConsumeVarint(response)
				if field == 4 && v != 1 {
					return "", errReceiverProof
				}
				if field == 6 {
					digest = v
				}
			} else {
				if kind != protowire.BytesType {
					return "", errReceiverProof
				}
				v, _ := protowire.ConsumeBytes(response)
				switch field {
				case 1:
					signature = v
				case 2:
					certificate = v
				case 5:
					echo = v
				}
			}
		}
		response = response[size:]
	}
	if digest != 1 || !bytes.Equal(echo, nonce) {
		return "", errReceiverProof
	}
	cert, err := x509.ParseCertificate(certificate)
	if err != nil || now.Before(cert.NotBefore) || now.After(cert.NotAfter) || cert.CheckSignature(x509.SHA256WithRSA, append(nonce[:len(nonce):len(nonce)], tlsCertificate...), signature) != nil {
		return "", errReceiverProof
	}
	key := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(key[:]), nil
}
