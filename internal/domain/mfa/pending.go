package mfa

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

func MakePendingToken(key []byte, userID uuid.UUID, next string, now time.Time) string {
	exp := now.Add(PendingTTL).Unix()
	payload := userID.String() + "|" + strconv.FormatInt(exp, 10) + "|" + base64.RawURLEncoding.EncodeToString([]byte(next))
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(payload))
	sig := hex.EncodeToString(mac.Sum(nil))
	return payload + "|" + sig
}

func ParsePendingToken(key []byte, token string, now time.Time) (userID uuid.UUID, next string, err error) {
	parts := strings.Split(token, "|")
	if len(parts) != 4 {
		return uuid.Nil, "", fmt.Errorf("bad token")
	}
	payload := parts[0] + "|" + parts[1] + "|" + parts[2]
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(payload))
	want := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(want), []byte(parts[3])) {
		return uuid.Nil, "", fmt.Errorf("bad signature")
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || now.Unix() > exp {
		return uuid.Nil, "", fmt.Errorf("expired")
	}
	id, err := uuid.Parse(parts[0])
	if err != nil {
		return uuid.Nil, "", err
	}
	nextBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return uuid.Nil, "", err
	}
	return id, string(nextBytes), nil
}
