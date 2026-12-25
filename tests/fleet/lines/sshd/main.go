// A small SSH server for a test container: sshd <port> <password> [authorized key file]. Runs "exec" requests with sh -c as root.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"

	"golang.org/x/crypto/ssh"
)

func main() {
	pw := os.Args[2]
	var key ssh.PublicKey
	if len(os.Args) > 3 {
		b, err := os.ReadFile(os.Args[3])
		if err == nil {
			key, _, _, _, _ = ssh.ParseAuthorizedKey(b)
		}
	}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			if c.User() == "root" && string(p) == pw {
				return nil, nil
			}
			return nil, fmt.Errorf("denied")
		},
		PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if key != nil && string(k.Marshal()) == string(key.Marshal()) {
				return nil, nil
			}
			return nil, fmt.Errorf("denied")
		},
	}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	s, _ := ssh.NewSignerFromKey(priv)
	cfg.AddHostKey(s)
	l, err := net.Listen("tcp", ":"+os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	for {
		c, err := l.Accept()
		if err != nil {
			continue
		}
		go func() {
			sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
			if err != nil {
				return
			}
			defer sc.Close()
			go ssh.DiscardRequests(reqs)
			for nc := range chans {
				ch, rq, err := nc.Accept()
				if err != nil {
					continue
				}
				go func() {
					for r := range rq {
						if r.Type != "exec" {
							r.Reply(false, nil)
							continue
						}
						var p struct{ C string }
						ssh.Unmarshal(r.Payload, &p)
						r.Reply(true, nil)
						if f, err := os.OpenFile("/tmp/sshd.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600); err == nil {
							fmt.Fprintf(f, "--- %s\n%s\n", sc.User(), p.C)
							f.Close()
						}
						cmd := exec.Command("sh", "-c", p.C)
						cmd.Stdout, cmd.Stderr = ch, ch.Stderr()
						in, _ := cmd.StdinPipe()
						go io.Copy(in, ch)
						code := 0
						if err := cmd.Run(); err != nil {
							code = 1
							if e, ok := err.(*exec.ExitError); ok {
								code = e.ExitCode()
							}
						}
						ch.SendRequest("exit-status", false, ssh.Marshal(struct{ S uint32 }{uint32(code)}))
						ch.Close()
					}
				}()
			}
		}()
	}
}
