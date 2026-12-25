package handler

import (
	"crypto/rand"
	"log"
	"net"
	"net/http"
	"sync"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/security"
)

// passwordTries slows down the guessing of passwords. Failures count for an
// account together with the address they come from, so a stranger who keeps
// failing does not keep the owner out. All names tried from one address count
// together as well: each check is work, also for names that do not exist.
type passwordTries struct {
	mu     sync.Mutex
	since  time.Time
	failed map[passwordTry]int
}

type passwordTry struct{ account, address string }

const (
	passwordTryWindow  = 10 * time.Minute
	triesPerAccount    = 10
	triesPerAddress    = 50
	maxRememberedTries = 10_000 // strangers choose the names
)

// start counts a password before it is checked, as many can be sent at once.
// It returns how long to wait when there were too many, else 0.
func (p *passwordTries) start(account, address string) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.since) >= passwordTryWindow || len(p.failed) >= maxRememberedTries {
		p.since, p.failed = time.Now(), make(map[passwordTry]int)
	}
	one, all := passwordTry{truncate(account, 100), address}, passwordTry{"", address}
	if p.failed[one] >= triesPerAccount || p.failed[all] >= triesPerAddress {
		return time.Until(p.since.Add(passwordTryWindow))
	}
	p.failed[one]++
	p.failed[all]++
	return 0
}

// passed forgets the failures before the right password.
func (p *passwordTries) passed(account, address string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	one := passwordTry{truncate(account, 100), address}
	p.failed[passwordTry{"", address}] -= p.failed[one]
	delete(p.failed, one)
}

// checkMissingAccount takes as long as checking a wrong password. The time of
// the answer would tell otherwise which names exist.
func checkMissingAccount(password string) {
	security.VerifyPassword(missingAccountHash(), password)
}

var missingAccountHash = sync.OnceValue(func() string {
	hash, _ := security.HashPassword(rand.Text())
	return hash
})

// refuseSignIn answers a failed sign-in and leaves a trace of it.
func refuseSignIn(w http.ResponseWriter, r *http.Request, account string, code int, msg string) {
	log.Printf("sign-in refused: account %q, address %s: %s", truncate(account, 100), resolvePeerClientIP(r), msg)
	response.WriteJSON(w, response.Err(code, msg))
}

// signInAddress is what one client counts as. With IPv6 a client has a whole
// /64 to choose its address from.
func signInAddress(r *http.Request) string {
	ip := resolvePeerClientIP(r)
	if ip.To4() == nil {
		ip = ip.Mask(net.CIDRMask(64, 128))
	}
	return ip.String()
}

// unfinishedSignIn is a sign-in with GitHub or a passkey that waits for its
// second half.
type unfinishedSignIn interface {
	startedBy() (address string, expires time.Time)
}

const (
	maxUnfinishedSignIns           = 1000
	maxUnfinishedSignInsPerAddress = 20
)

// makeRoom drops the expired sign-ins, and the oldest one when there are too
// many. It takes one of the same address first: somebody who starts thousands
// of them only pushes out his own.
func makeRoom[T unfinishedSignIn](pending map[string]T, address string) {
	now := time.Now()
	var oldest, oldestHere string
	var since, sinceHere time.Time
	here := 0
	for id, p := range pending {
		from, expires := p.startedBy()
		if now.After(expires) {
			delete(pending, id)
			continue
		}
		if oldest == "" || expires.Before(since) {
			oldest, since = id, expires
		}
		if from != address {
			continue
		}
		here++
		if oldestHere == "" || expires.Before(sinceHere) {
			oldestHere, sinceHere = id, expires
		}
	}
	if here >= maxUnfinishedSignInsPerAddress {
		delete(pending, oldestHere)
	} else if len(pending) >= maxUnfinishedSignIns {
		delete(pending, oldest)
	}
}
