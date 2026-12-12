package db

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"veylo/internal/kit/fsx"
)

func Backup(ctx context.Context, d *DB, dir string, keep int) (string, error) {
	if d.readOnly {
		return "", fmt.Errorf("db: backup of a read-only database")
	}
	if keep <= 0 {
		keep = 3
	}
	if err := fsx.EnsureDir(dir); err != nil {
		return "", err
	}
	name := "veylo-" + time.Now().UTC().Format("20060102-150405.000000000") + ".db"
	dst := filepath.Join(dir, name)
	quoted := "'" + strings.ReplaceAll(dst, "'", "''") + "'"
	if _, err := d.write.ExecContext(ctx, "VACUUM INTO "+quoted); err != nil {
		return "", fmt.Errorf("db: backup to %s: %w", dst, err)
	}
	if err := pruneBackups(dir, keep); err != nil {
		return dst, err
	}
	return dst, nil
}

func pruneBackups(dir string, keep int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("db: list backups: %w", err)
	}
	type item struct {
		name string
		mod  time.Time
	}
	var backups []item
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".db" {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		backups = append(backups, item{name: e.Name(), mod: info.ModTime()})
	}
	if len(backups) <= keep {
		return nil
	}
	sort.Slice(backups, func(i, j int) bool { return backups[i].mod.After(backups[j].mod) })
	for _, old := range backups[keep:] {
		if err := os.Remove(filepath.Join(dir, old.name)); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("db: remove old backup %s: %w", old.name, err)
		}
	}
	return nil
}

func (d *DB) IntegrityCheck(ctx context.Context) ([]string, error) {
	rows, err := d.read.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return nil, Classify(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, Classify(err)
		}
		out = append(out, s)
	}
	return out, Classify(rows.Err())
}
