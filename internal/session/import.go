package session

import (
	"bytes"
	"encoding/json/v2"
	"strconv"
	"strings"
	"time"
)

// Import makes a session for the hosts named of what other tools write: a cookies.txt, or
// a storage state of Playwright. What these hold beside it is passed over.
func Import(text []byte, hosts []string, now time.Time) (*State, error) {
	s := &State{}
	if text = bytes.TrimPrefix(text, []byte("\ufeff")); bytes.HasPrefix(bytes.TrimSpace(text), []byte("{")) {
		var held struct {
			Cookies []struct {
				Cookie
				Partition any `json:"partitionKey"` // for the page of another site that shows this one
			} `json:"cookies"`
			Origins []Origin `json:"origins"`
		}
		if err := json.Unmarshal(text, &held); err != nil {
			return nil, invalid("the file is not a storage state webb can read")
		}
		for _, c := range held.Cookies {
			if c.Partition == nil {
				s.Cookies = append(s.Cookies, c.Cookie)
			}
		}
		s.Origins = held.Origins
	} else if err := s.lines(string(text)); err != nil {
		return nil, err
	}
	// A browser's cookies are for many hosts, and one of another that webb could not send
	// is no mistake in this session.
	s.Hosts = hosts
	if err := s.named(); err != nil {
		return nil, err
	}
	var mine []Cookie
	for _, c := range s.Cookies {
		if strings.Trim(c.Domain, ".") != "" && s.wants(c) {
			mine = append(mine, c)
		}
	}
	s.Cookies = mine
	return s, s.Check(now)
}

// lines reads a cookies.txt: https://curl.se/docs/http-cookies.html#file-format.
func (s *State) lines(text string) error {
	for i, line := range strings.Split(text, "\n") {
		line, only := strings.CutPrefix(strings.TrimSuffix(line, "\r"), "#HttpOnly_")
		if strings.TrimSpace(line) == "" || !only && line[0] == '#' {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) == 6 {
			parts = append(parts, "") // an empty value, whose tab an editor took away
		}
		if len(parts) != 7 {
			return invalid("line %d is not one of a cookies.txt, which has 7 parts with tabs between them", i+1)
		}
		expires, err := strconv.ParseFloat(parts[4], 64)
		if err != nil {
			return invalid("line %d: the end of the cookie is not a time in seconds", i+1)
		}
		if expires <= 0 {
			expires = -1
		}
		c := Cookie{Name: parts[5], Value: parts[6], Domain: strings.TrimPrefix(parts[0], "."), Path: parts[2], Expires: expires, HTTPOnly: only, Secure: parts[3] == "TRUE"}
		if parts[1] == "TRUE" {
			c.Domain = "." + c.Domain
		}
		s.Cookies = append(s.Cookies, c)
	}
	return nil
}
