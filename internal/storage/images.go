package storage

import "strconv"

// ImagePrefetchSince returns the date (ms) from which mail counts as new for
// image prefetching, recording now the first time.
func (s *Store) ImagePrefetchSince(now int64) (int64, error) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if _, err := s.db.Exec(`INSERT OR IGNORE INTO app_settings (key, value) VALUES ('image_prefetch_since', ?)`, strconv.FormatInt(now, 10)); err != nil {
		return 0, err
	}
	var v int64
	err := s.db.QueryRow(`SELECT CAST(value AS INTEGER) FROM app_settings WHERE key = 'image_prefetch_since'`).Scan(&v)
	return v, err
}

// ImagePrefetchQueue lists new mail whose images have not been looked at,
// newest first. Only ID and AccountID are set.
func (s *Store) ImagePrefetchQueue(since int64, limit int) ([]Message, error) {
	rows, err := s.db.Query(`SELECT id, account_id FROM messages WHERE images_prefetched = 0 AND internal_date >= ?
		ORDER BY internal_date DESC LIMIT ?`, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.AccountID); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MarkImagesPrefetched takes a message out of the queue.
func (s *Store) MarkImagesPrefetched(accountID, messageID string) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, err := s.db.Exec(`UPDATE messages SET images_prefetched = 1 WHERE id = ? AND account_id = ?`, messageID, accountID)
	return err
}
