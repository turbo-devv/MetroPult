package main

import (
	"net"
	"strconv"
	"strings"
)

type udpLink struct {
	name string
	c    *net.UDPConn
}

// openUDP talks to one address only: a connected socket drops what others send.
func openUDP(host string, port int, recv func(string)) (Link, error) {
	a, err := net.ResolveUDPAddr("udp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	c, err := net.DialUDP("udp", nil, a)
	if err != nil {
		return nil, err
	}
	go func() {
		b := make([]byte, 1500)
		for {
			n, err := c.Read(b)
			if err != nil {
				if strings.Contains(err.Error(), "closed") {
					return
				}
				continue // "refused" while the board is away
			}
			for _, l := range strings.Split(string(b[:n]), "\n") {
				if l != "" {
					recv(l)
				}
			}
		}
	}()
	return &udpLink{"UDP " + a.String(), c}, nil
}

func (u *udpLink) Name() string { return u.name }
func (u *udpLink) Close()       { u.c.Close() }

// Write never fails for good: the board may be switched on later.
func (u *udpLink) Write(line string) error {
	u.c.Write([]byte(line))
	return nil
}
