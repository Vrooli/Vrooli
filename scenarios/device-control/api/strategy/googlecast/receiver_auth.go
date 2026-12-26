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

	wirev1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/wire"

	"google.golang.org/protobuf/proto"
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
	challenge, err := proto.Marshal(&wirev1.DeviceAuthMessage{
		Challenge: &wirev1.DeviceAuthMessage_Challenge{
			SenderNonce: nonce, HashAlgorithm: proto.Uint64(1),
		},
	})
	if err != nil {
		return "", errReceiverProof
	}
	msg := castMessage{SourceID: "sender-0", DestinationID: "receiver-0", Namespace: deviceAuthNS, PayloadBinary: challenge}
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
	var message wirev1.DeviceAuthMessage
	if err := proto.Unmarshal(payload, &message); err != nil || len(message.ProtoReflect().GetUnknown()) != 0 || message.Challenge != nil || message.Response == nil {
		return "", errReceiverProof
	}
	response := message.Response
	if len(response.ProtoReflect().GetUnknown()) != 0 {
		return "", errReceiverProof
	}
	if response.HashAlgorithm != nil && *response.HashAlgorithm != 1 {
		return "", errReceiverProof
	}
	if response.SignatureAlgorithm == nil || *response.SignatureAlgorithm != 1 {
		return "", errReceiverProof
	}
	if len(response.Signature) == 0 || len(response.Certificate) == 0 || !bytes.Equal(response.SenderNonce, nonce) {
		return "", errReceiverProof
	}
	cert, err := x509.ParseCertificate(response.Certificate)
	if err != nil || now.Before(cert.NotBefore) || now.After(cert.NotAfter) || cert.CheckSignature(x509.SHA256WithRSA, append(nonce[:len(nonce):len(nonce)], tlsCertificate...), response.Signature) != nil {
		return "", errReceiverProof
	}
	key := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(key[:]), nil
}
