package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// The fixed words of the reason of an approval's entry about the later cards
// of a split (ADR 0010). Each is the store's, never the developer's note, and
// the first and third are followed by the cards they name, as "#3, #5".
const (
	// PostedPrefix begins the reason of an approval that posted its later
	// cards, followed by them.
	PostedPrefix = "posted its later cards: "
	// NotPostedPrefix begins the reason of an approval whose spec's section
	// of later cards could not be read, followed by why.
	NotPostedPrefix = "its later cards were not posted: "
	// EarlierPrefix begins the reason of an approval of a card whose later
	// cards an earlier approval posted, followed by them.
	EarlierPrefix = "its later cards were posted at an earlier approval: "
)

// Later is what an approval posts of the later cards of a split, as the web
// read them from the card's newest spec: the run of that spec, the cards'
// texts, in order, and the problem of a section that could not be read, ""
// when there is none.
type Later struct {
	Spec    string
	Cards   []string
	Problem string
}

// writeLater writes, in an approval's transaction after the card's row, what
// l says of the card's later cards, and returns the reason of the approval's
// entry, "" for none. A spec that is no longer the card's newest is refused
// with ErrRefused. A card that already has later cards gets none again, and a
// section that could not be read posts none. Otherwise each card is written
// in the approved card's repo, in the backlog waiting for room, since the
// approval's time, with the card as its origin and two entries of the
// developer: not started, then queued for its predecessor, which is the
// approved card for the first and the card written just before for each next
// one.
func writeLater(tx *sql.Tx, card int64, l Later) (string, error) {
	var newest string
	err := tx.QueryRow(`SELECT run FROM specs WHERE card = ? AND kind = ? ORDER BY rowid DESC LIMIT 1`, card, KindSpec).Scan(&newest)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if newest != l.Spec {
		return "", fmt.Errorf("%w: the spec changed since it was read; read it again", ErrRefused)
	}
	posted, err := laterOf(tx, card)
	if err != nil {
		return "", err
	}
	switch {
	case len(posted) > 0:
		return EarlierPrefix + cards(posted), nil
	case l.Problem != "":
		return NotPostedPrefix + l.Problem, nil
	case len(l.Cards) == 0:
		return "", nil
	}
	c, err := readCard(tx, card)
	if err != nil {
		return "", err
	}
	// The approval's time, which change has just written as the card's since.
	var at string
	if err := tx.QueryRow(`SELECT since FROM cards WHERE id = ?`, card).Scan(&at); err != nil {
		return "", err
	}
	predecessor := card
	var ids []int64
	for _, text := range l.Cards {
		res, err := tx.Exec(`INSERT INTO cards (text, repo, stage, waits_for, since, origin) VALUES (?, ?, ?, ?, ?, ?)`,
			text, c.Repo, queued.Stage, queued.WaitsFor, at, card)
		if err != nil {
			return "", err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return "", err
		}
		if _, err := tx.Exec(`INSERT INTO entries (card, at, cause, stage, waits_for) VALUES (?, ?, ?, ?, ?)`,
			id, at, CauseDeveloper, Backlog, Developer); err != nil {
			return "", err
		}
		if _, err := tx.Exec(`INSERT INTO entries (card, at, cause, stage, waits_for, reason) VALUES (?, ?, ?, ?, ?, ?)`,
			id, at, CauseDeveloper, queued.Stage, queued.WaitsFor, QueuedPrefix+cards([]int64{predecessor})); err != nil {
			return "", err
		}
		if _, err := tx.Exec(`INSERT INTO predecessors (card, predecessor) VALUES (?, ?)`, id, predecessor); err != nil {
			return "", err
		}
		ids = append(ids, id)
		predecessor = id
	}
	return PostedPrefix + cards(ids), nil
}

// laterOf reads the cards whose origin is the card, in ID order.
func laterOf(q querier, card int64) ([]int64, error) {
	rows, err := q.Query(`SELECT id FROM cards WHERE origin = ? ORDER BY id`, card)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, errorsOf(rows)
}

// LaterCards reads the cards split off the card, those whose origin it is, in
// ID order; none for a card that was not split.
func (s *Store) LaterCards(card int64) ([]int64, error) {
	return laterOf(s.db, card)
}
