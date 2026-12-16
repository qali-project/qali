package domain

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var projectCode = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,31}$`)
var issueCode = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,31}-[1-9][0-9]{0,17}$`)
var hostName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
var typeID = regexp.MustCompile(`^[1-9][0-9]{0,17}$`)

func Mapping(project, issueType string) bool {
	return projectCode.MatchString(project) && typeID.MatchString(issueType)
}
func AllowedIssue(project, key string) bool {
	return issueCode.MatchString(key) && strings.HasPrefix(key, project+"-")
}
func HookURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && len(raw) <= 2048 && u.Scheme == "https" && u.User == nil && u.Fragment == "" && u.Host == u.Hostname() && hostName.MatchString(u.Host) && !strings.HasSuffix(u.Host, ".localhost") && !strings.HasSuffix(u.Host, ".local")
}

func Signature(key []byte, stamp string, body []byte) string {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(stamp + "."))
	h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

func Verified(key []byte, stamp string, body []byte, sig string, now time.Time) bool {
	seconds, err := strconv.ParseInt(stamp, 10, 64)
	return err == nil && seconds >= now.Unix()-300 && seconds <= now.Unix()+300 && hmac.Equal([]byte(sig), []byte(Signature(key, stamp, body)))
}

func RemoteState(category string) string {
	switch category {
	case "done":
		return "resolved"
	case "new", "indeterminate":
		return "open"
	}
	return ""
}

func Newer(incoming, current time.Time) bool { return incoming.After(current) }

func DeliveryState(code, attempt int) string {
	if code >= 200 && code < 300 {
		return "delivered"
	}
	if attempt < 5 && (code == 0 || code == 408 || code == 429 || code >= 500) {
		return "retry"
	}
	return "dead"
}
