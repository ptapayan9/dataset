// Package masterdata loads reference data (customers, parts and their
// components) so ingest can reject events that refer to anything unknown.
package masterdata

import (
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/ptapayan9/dataset/api/design/customer"
	"github.com/ptapayan9/dataset/api/design/part"
	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

const loadedBy = "masterdata"

// Service loads master data.
type Service interface {
	// Load upserts everything in md in one transaction; existing rows are kept.
	Load(rc *reqctx.Context, md model.MasterData) (model.MasterLoadResult, error)
}

type service struct {
	db        *datastore.DB
	customers customer.Service
	parts     part.Service
}

// NewService returns the master-data service.
func NewService(db *datastore.DB, cu customer.Service, pa part.Service) Service {
	return &service{db: db, customers: cu, parts: pa}
}

func validate(md model.MasterData) error {
	for _, c := range md.Customers {
		if c == "" || len(c) > model.MaxIDLength {
			return errorhandler.New(errorhandler.CodeInvalidQuery, "customer ids must be 1–128 characters")
		}
	}
	for _, p := range md.Parts {
		if p.PartID == "" || len(p.PartID) > model.MaxIDLength {
			return errorhandler.New(errorhandler.CodeInvalidQuery, "part_id must be 1–128 characters")
		}
		for _, c := range p.Components {
			if c == "" || len(c) > model.MaxIDLength {
				return errorhandler.New(errorhandler.CodeInvalidQuery, "component ids must be 1–128 characters")
			}
		}
	}
	return nil
}

func (s *service) Load(rc *reqctx.Context, md model.MasterData) (model.MasterLoadResult, error) {
	if err := validate(md); err != nil {
		return model.MasterLoadResult{}, err
	}
	var res model.MasterLoadResult
	err := s.db.InTx(rc, pgx.TxOptions{}, func(tx pgx.Tx) error {
		lrc := rc.WithTx(tx)
		for _, c := range md.Customers {
			if _, err := s.customers.FindOrCreate(lrc, c, loadedBy); err != nil {
				return err
			}
			res.Customers++
		}
		for _, p := range md.Parts {
			parent, err := s.parts.FindOrCreate(lrc, p.PartID, p.Material, nil, loadedBy)
			if err != nil {
				return err
			}
			res.Parts++
			for _, c := range p.Components {
				if _, err := s.parts.FindOrCreate(lrc, c, p.Material, parent, loadedBy); err != nil {
					return err
				}
				res.Components++
			}
		}
		return nil
	})
	if err != nil {
		return model.MasterLoadResult{}, fmt.Errorf("master data: %w", err)
	}
	return res, nil
}
