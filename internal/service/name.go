// Package service attaches connection statistics to listening sockets and
// provides the small port-to-service name map used by reports.
package service

// Name returns a short service name for a well-known port, or "".
func Name(port uint16) string {
	switch port {
	case 22:
		return "ssh"
	case 53:
		return "domain"
	case 80:
		return "http"
	case 123:
		return "ntp"
	case 143:
		return "imap"
	case 443:
		return "https"
	case 465:
		return "smtps"
	case 587:
		return "submission"
	case 993:
		return "imaps"
	case 995:
		return "pop3s"
	case 3306:
		return "mysql"
	case 3478, 3479:
		return "stun"
	case 4070:
		return "spotify"
	case 5222, 5223:
		return "xmpp"
	case 5349:
		return "stuns"
	case 5432:
		return "postgresql"
	case 6379:
		return "redis"
	case 8009:
		return "cast"
	case 27017:
		return "mongodb"
	}
	return ""
}
