package database

import (
	"context"
	"time"

	ent "entgo.io/ent"
	"entgo.io/ent/dialect/sql"

	gen "github.com/hezbims/kiossku-golang-be/ent"
	"github.com/hezbims/kiossku-golang-be/ent/hook"
	"github.com/hezbims/kiossku-golang-be/ent/intercept"
	"github.com/hezbims/kiossku-golang-be/ent/mixin"
)

// registerSoftDelete makes user queries hide soft-deleted rows and turns
// delete mutations into updates that set deleted_at.
func registerSoftDelete(client *gen.Client) {
	client.User.Intercept(
		intercept.TraverseFunc(func(ctx context.Context, q intercept.Query) error {
			if mixin.IsSoftDeleteSkipped(ctx) {
				return nil
			}
			q.WhereP(sql.FieldIsNull("deleted_at"))
			return nil
		}),
	)

	client.User.Use(
		hook.On(
			func(next ent.Mutator) ent.Mutator {
				return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
					if mixin.IsSoftDeleteSkipped(ctx) {
						return next.Mutate(ctx, m)
					}

					mx, ok := m.(interface {
						SetOp(ent.Op)
						Client() *gen.Client
						SetDeletedAt(time.Time)
						WhereP(...func(*sql.Selector))
					})
					if !ok {
						return next.Mutate(ctx, m)
					}

					mx.SetOp(ent.OpUpdate)
					mx.SetDeletedAt(time.Now())
					return mx.Client().Mutate(ctx, m)
				})
			},
			ent.OpDeleteOne|ent.OpDelete,
		),
	)
}
