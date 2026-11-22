package main

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"strings"
)

type challengeTag struct {
	Group, ID, Name string
}

// Vocabulary order is also the display and catalog order. Tags are database
// metadata only, independent of frozen challenge files and their content hash.
var challengeTagVocabulary = []challengeTag{
	{"Language", "lang-typescript", "TypeScript"},
	{"Language", "lang-dart", "Dart"},
	{"Language", "lang-go", "Go"},
	{"Language", "lang-python", "Python"},
	{"Language", "lang-cpp", "C++"},
	{"Language", "lang-sql", "SQL"},
	{"Language", "lang-ppc-asm", "PowerPC asm"},
	{"Domain", "domain-web", "Web"},
	{"Domain", "domain-mobile", "Mobile/UI"},
	{"Domain", "domain-native", "Native"},
	{"Domain", "domain-systems", "Systems"},
	{"Domain", "domain-data", "Data"},
	{"Domain", "domain-reverse", "Reverse engineering"},
	{"Task", "task-bugfix", "Bug fix"},
	{"Task", "task-feature", "Feature"},
	{"Task", "task-refactor", "Refactor"},
	{"Task", "task-performance", "Performance"},
	{"Task", "task-decompile", "Decompile"},
}

func knownChallengeTag(id string) bool {
	for _, tag := range challengeTagVocabulary {
		if tag.ID == id {
			return true
		}
	}
	return false
}

func orderedChallengeTags(ids map[string]bool) []challengeTag {
	tags := make([]challengeTag, 0)
	for _, tag := range challengeTagVocabulary {
		if ids[tag.ID] {
			tags = append(tags, tag)
		}
	}
	return tags
}

func challengeTagIDs(tags []challengeTag) []string {
	ids := make([]string, 0, len(tags))
	for _, tag := range tags {
		ids = append(ids, tag.ID)
	}
	return ids
}

// Read tags in one query, closing rows before callers query on the single DB connection.
func loadChallengeTags(ctx context.Context, db *sql.DB, id string) (map[string][]challengeTag, error) {
	rows, err := db.QueryContext(ctx, "SELECT challenge_id,tag FROM challenge_tags WHERE (?='' OR challenge_id=?)", id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sets := map[string]map[string]bool{}
	for rows.Next() {
		var challenge, tag string
		if err := rows.Scan(&challenge, &tag); err != nil {
			return nil, err
		}
		if sets[challenge] == nil {
			sets[challenge] = map[string]bool{}
		}
		sets[challenge][tag] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	result := map[string][]challengeTag{}
	for challenge, tags := range sets {
		result[challenge] = orderedChallengeTags(tags)
	}
	return result, nil
}

func setChallengeTags(ctx context.Context, db *sql.DB, id string, ids []string, apply bool, out io.Writer) error {
	set := map[string]bool{}
	for _, tag := range ids {
		if !knownChallengeTag(tag) {
			return fmt.Errorf("unknown tag %q", tag)
		}
		set[tag] = true
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists string
	if err := tx.QueryRowContext(ctx, "SELECT id FROM challenges WHERE id=?", id).Scan(&exists); err == sql.ErrNoRows {
		return fmt.Errorf("unknown challenge %q", id)
	} else if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT tag FROM challenge_tags WHERE challenge_id=?", id)
	if err != nil {
		return err
	}
	current := map[string]bool{}
	for rows.Next() {
		var tag string
		if err := rows.Scan(&tag); err != nil {
			rows.Close()
			return err
		}
		current[tag] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	tags := orderedChallengeTags(set)
	fmt.Fprintf(out, "%s\nCurrent: [%s]\nNew: [%s]\n", id, strings.Join(challengeTagIDs(orderedChallengeTags(current)), " "), strings.Join(challengeTagIDs(tags), " "))
	if !apply {
		fmt.Fprintln(out, "Dry run; use --yes to replace tags.")
		return nil
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM challenge_tags WHERE challenge_id=?", id); err != nil {
		return err
	}
	for _, tag := range tags {
		if _, err := tx.ExecContext(ctx, "INSERT INTO challenge_tags(challenge_id,tag) VALUES(?,?)", id, tag.ID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	fmt.Fprintln(out, "Tags replaced.")
	return nil
}

func listChallengeTags(ctx context.Context, db *sql.DB, id string, out io.Writer) error {
	tags, err := loadChallengeTags(ctx, db, id)
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, "SELECT id FROM challenges WHERE (?='' OR id=?) ORDER BY id", id, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var challenge string
		if err := rows.Scan(&challenge); err != nil {
			return err
		}
		found = true
		fmt.Fprintf(out, "%s: [%s]\n", challenge, strings.Join(challengeTagIDs(tags[challenge]), " "))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if id != "" && !found {
		return fmt.Errorf("unknown challenge %q", id)
	}
	return nil
}

type challengeTagFilter struct {
	Name, URL string
	Selected  bool
}

func filterChallengeCards(cards []challengeCard, selected string) ([]challengeCard, []challengeTagFilter) {
	if !knownChallengeTag(selected) {
		selected = ""
	}
	used := map[string]bool{}
	filtered := make([]challengeCard, 0, len(cards))
	for _, card := range cards {
		matches := selected == ""
		for _, tag := range card.Tags {
			used[tag.ID] = true
			if tag.ID == selected {
				matches = true
			}
		}
		if matches {
			filtered = append(filtered, card)
		}
	}
	filters := []challengeTagFilter{{Name: "All", URL: "/", Selected: selected == ""}}
	for _, tag := range orderedChallengeTags(used) {
		filters = append(filters, challengeTagFilter{Name: tag.Name, URL: "/?tag=" + tag.ID, Selected: selected == tag.ID})
	}
	return filtered, filters
}
