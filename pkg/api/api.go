package api

import (
	"net/http"

	"go.uber.org/zap"
)

type Api struct {
	logger *zap.SugaredLogger
}

func New(logger *zap.SugaredLogger) *Api {
	return &Api{
		logger: logger,
	}
}

func (a *Api) HelloHandler(w http.ResponseWriter, _ *http.Request) {
	a.logger.Info("HelloHandler called")
	w.WriteHeader(http.StatusOK)
	_, err := w.Write([]byte("Hello, CardConjurer!"))
	if err != nil {
		a.logger.Errorw("Error writing response", "error", err)
	}
}
