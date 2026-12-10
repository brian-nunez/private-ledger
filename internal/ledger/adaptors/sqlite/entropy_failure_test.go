package sqlite_test

import (
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
	"github.com/brian-nunez/private-ledger/internal/ledger/adaptors/sqlite"
)

var errReadEntropy = errors.New("fixture entropy exhausted")

func failReadEntropy(repo *sqlite.Repository, successfulIDs int) {
	sqlite.SetIDGenerator(repo, func() (string, error) {
		if successfulIDs == 0 {
			return "", errReadEntropy
		}

		successfulIDs--

		return domain.NewID()
	})
}

func TestRepositoryRollsBackEditWhenEntropyFails(t *testing.T) {
	t.Parallel()

	repo := openTestRepo(t)
	ctx := t.Context()
	id := commitSampleStatement(t, repo, "batch", "hash")

	failReadEntropy(repo, 0)

	_, err := repo.EditTransactionField(ctx, id, ledger.FieldDisplayDescription, "Edited", "test")
	if !errors.Is(err, errReadEntropy) {
		t.Fatalf("EditTransactionField = %v, want entropy failure", err)
	}

	requireReadError(t, err, "generate audit event id")

	tx, err := repo.GetTransaction(ctx, id)
	if err != nil || tx.DisplayDescription != tx.RawDescription || len(tx.OverriddenFields) != 0 {
		t.Errorf("failed edit changed transaction: %+v, %v", tx, err)
	}
}
