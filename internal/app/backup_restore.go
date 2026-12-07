package app

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"app/internal/backend"
	"app/internal/diaglog"
	"app/internal/statefile"
)

type backupReplacement struct {
	staged       string
	target       string
	saved        string
	keepOriginal bool
}

// replaceBackupFiles keeps each original until the state, drafts and identity have all committed.
func replaceBackupFiles(stage string, files []backupReplacement, finish func() error) (err error) {
	applied := 0
	defer func() {
		if err == nil {
			return
		}
		for i := applied - 1; i >= 0; i-- {
			f := files[i]
			if moveErr := os.Rename(f.target, f.staged); moveErr != nil && !errors.Is(moveErr, fs.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("保留原数据时出错：%w", moveErr))
				continue
			}
			if f.saved != "" {
				if moveErr := os.Rename(f.saved, f.target); moveErr != nil {
					err = errors.Join(err, fmt.Errorf("保留原数据时出错：%w", moveErr))
				}
			}
		}
	}()
	for i, f := range files {
		if err := os.MkdirAll(filepath.Dir(f.target), 0o700); err != nil {
			return err
		}
		saved := filepath.Join(stage, "previous-"+strconv.Itoa(i))
		if f.keepOriginal {
			saved = statefile.RecoveryPath(f.target)
		}
		if err := os.Rename(f.target, saved); err == nil {
			files[i].saved = saved
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		applied++
		if err := os.Rename(f.staged, f.target); err != nil {
			return err
		}
	}
	return finish()
}

func stageDrafts(stage, root string, files []*zip.File) ([]backupReplacement, error) {
	folders := map[string][]*zip.File{}
	for _, f := range files {
		folder := path.Dir(strings.TrimPrefix(f.Name, backupDrafts))
		folders[folder] = append(folders[folder], f)
	}
	var replacements []backupReplacement
	for folder, files := range folders {
		staged := filepath.Join(stage, "draft-"+strconv.Itoa(len(replacements)))
		if err := os.Mkdir(staged, 0o700); err != nil {
			return nil, err
		}
		if err := extractDraft(staged, files); err != nil {
			return nil, fmt.Errorf("无法读取备份中的草稿：%w", err)
		}
		replacements = append(replacements, backupReplacement{staged: staged, target: filepath.Join(root, folder)})
	}
	return replacements, nil
}

func discardRestoreStage(stage string, files []backupReplacement) {
	for _, f := range files {
		if f.saved != "" {
			// A surviving original from a failed rollback is still recoverable here.
			if _, err := os.Stat(f.saved); err == nil {
				diaglog.Warnf("backup: recovery data retained in %s", stage)
				return
			}
		}
	}
	os.RemoveAll(stage)
}

type stagedBackup struct {
	dir, stage string
	files      []backupReplacement
}

func stageBackup(dir string, f backupFile, parts partSet) (*stagedBackup, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp(dir, ".backup-restore-")
	if err != nil {
		return nil, err
	}
	restore := &stagedBackup{dir: dir, stage: stage}
	if parts[partDrafts] {
		restore.files, err = stageDrafts(stage, filepath.Join(dir, "compose-drafts"), f.drafts)
		if err != nil {
			os.RemoveAll(stage)
			return nil, err
		}
	}
	return restore, nil
}

func (r *stagedBackup) apply(ctx context.Context, current backend.Backend, next localState, f backupFile, parts partSet) (_ backend.Backend, err error) {
	defer func() {
		if err != nil {
			discardRestoreStage(r.stage, r.files)
			return
		}
		os.RemoveAll(r.stage)
	}()
	if err := writeLocalState(r.stage, next); err != nil {
		return nil, err
	}
	const stateFile = "local-state.json"
	r.files = append(r.files, backupReplacement{
		staged: filepath.Join(r.stage, stateFile), target: filepath.Join(r.dir, stateFile), keepOriginal: next.readErr != nil,
	})
	restored := current
	err = replaceBackupFiles(r.stage, r.files, func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if parts[partAccounts] || parts[partDevice] {
			var err error
			restored, err = current.RestoreIdentity(f.Identity, parts.identity())
			return err
		}
		return nil
	})
	return restored, err
}
