package shop

const consoleCols = `SELECT c.id, c.name, c.type, c.ip, coalesce(c.host_id,''), c.rate_id, r.name, c.position, c.credentials IS NOT NULL, c.hold_title
  FROM consoles c JOIN rates r ON r.id=c.rate_id WHERE c.active=1 `

func (s *Shop) consoles(where string, args ...any) []Console {
	list := []Console{}
	holds := map[int64]string{}
	s.db.Each(consoleCols+where, args, func(scan func(...any)) {
		var c Console
		var hold string
		scan(&c.ID, &c.Name, &c.Type, &c.IP, &c.HostID, &c.RateID, &c.RateName, &c.Position, &c.Paired, &hold)
		holds[c.ID] = hold
		list = append(list, c)
	})
	for i := range list {
		c := &list[i]
		l := s.liveOf(c.ID)
		c.Power, c.TitleID, c.TitleName, c.LastSeen, c.Command = l.power, l.titleID, l.titleName, l.lastSeen, l.command
		c.Playing = l.power == "awake" && l.billable
		c.Unbilled = c.Playing && holds[c.ID] == l.titleID
		c.Session = s.openFor(c.ID)
	}
	return list
}

func (s *Shop) Consoles() []Console {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.consoles(`ORDER BY c.position, c.id`)
}

func (s *Shop) Console(id int64) *Console {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l := s.consoles(`AND c.id=?`, id); len(l) > 0 {
		return &l[0]
	}
	return nil
}

// Unpaid lists closed bills nobody has collected, oldest first.
func (s *Shop) Unpaid() []Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.query(`WHERE s.status='ended' ORDER BY s.ended_at`)
}
