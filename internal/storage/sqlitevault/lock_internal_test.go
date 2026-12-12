package sqlitevault

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestExclusiveLockBlocksOpenUntilReleased(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "new.db")

	v, err := NewVaultBuilder().WithPath(path).Build()
	if err != nil {
		t.Fatal(err)
	}

	lock, err := acquireVaultLock(path, true)
	if err != nil {
		t.Fatal(err)
	}

	if err = v.Open(t.Context()); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("open during restore: %v", err)
	}

	if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("blocked open touched database: %v", err)
	}

	releaseVaultLock(lock)

	if err = v.Open(t.Context()); err != nil {
		t.Fatal(err)
	}

	if err = v.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreRequiresBothLocksWithoutSidecars(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	src := filepath.Join(dir, "backup.db")
	dst := filepath.Join(dir, "vault.db")

	for _, path := range []string{src, dst} {
		lock, err := acquireVaultLock(path, false)
		if err != nil {
			t.Fatal(err)
		}

		_, err = Restore(t.Context(), src, dst, "")

		releaseVaultLock(lock)

		if !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("restore with %s in use: %v", path, err)
		}

		retry, lockErr := acquireVaultLock(src, true)
		if lockErr != nil {
			t.Fatal(lockErr)
		}

		releaseVaultLock(retry)
	}

	if err := os.WriteFile(dst, []byte("unchanged"), filePerms); err != nil {
		t.Fatal(err)
	}

	if _, err := Restore(t.Context(), src, filepath.Join(dst, "nested.db"), ""); err == nil {
		t.Fatal("accepted a regular file as parent")
	}
}

func TestVaultReadersShareLockUntilLastClose(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "vault.db")

	readers := make([]*Vault, 0, 2)

	for range 2 {
		v, err := NewVaultBuilder().WithPath(path).Build()
		if err != nil {
			t.Fatal(err)
		}

		if err = v.Open(t.Context()); err != nil {
			t.Fatal(err)
		}

		readers = append(readers, v)
	}

	for _, v := range readers {
		if _, err := acquireVaultLock(path, true); err == nil {
			t.Fatal("exclusive lock granted while open")
		}

		if err := v.Close(); err != nil {
			t.Fatal(err)
		}
	}

	lock, err := acquireVaultLock(path, true)
	if err != nil {
		t.Fatal(err)
	}

	releaseVaultLock(lock)
}

func TestVaultLockFailureDoesNotOpenSQLite(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "vault.db")
	if err := os.Mkdir(path+".lock", dirPerms); err != nil {
		t.Fatal(err)
	}

	v, err := NewVaultBuilder().WithPath(path).Build()
	if err != nil {
		t.Fatal(err)
	}

	if err = v.Open(t.Context()); !errors.Is(err, ErrInvalidConfig) || v.DB() != nil {
		t.Fatalf("opened without a usable lock: %v", err)
	}
}
