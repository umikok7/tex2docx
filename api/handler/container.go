package handler

import (
	"context"
	"tex2docx-server/config"
	"tex2docx-server/dao"
	"tex2docx-server/service/conversion"
)

type ApiContainer struct{ Conversion *conversion.Service }

func NewApiContainer(ctx context.Context) (*ApiContainer, error) {
	cfg := config.GetAll()
	store := dao.NewConversionDAO(cfg.Conversion.DataDir)
	svc, e := conversion.NewService(ctx, cfg.Conversion, store, dao.NewEngine())
	if e != nil {
		return nil, e
	}
	return &ApiContainer{Conversion: svc}, nil
}
