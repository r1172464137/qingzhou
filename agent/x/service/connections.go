package service

import (
	"net"
	"sync"
)

// clientConns are the open connections of all services, by the name of the
// service and the session. They outlive a change of their service, which puts
// another one of the same name in its place.
var clientConns = connTable{services: make(map[string]map[string]net.Conn)}

type connTable struct {
	mu       sync.Mutex
	services map[string]map[string]net.Conn
}

func (t *connTable) add(service, sid string, conn net.Conn) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.services[service] == nil {
		t.services[service] = make(map[string]net.Conn)
	}
	t.services[service][sid] = conn
}

func (t *connTable) remove(service, sid string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.services[service], sid)
	if len(t.services[service]) == 0 {
		delete(t.services, service)
	}
}

// CloseConnections ends the open connections of a service. Close it first, or
// there will be new ones.
func CloseConnections(service string) {
	clientConns.mu.Lock()
	open := clientConns.services[service]
	delete(clientConns.services, service)
	clientConns.mu.Unlock()
	for _, conn := range open {
		conn.Close()
	}
}
