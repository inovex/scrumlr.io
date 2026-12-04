package boardtemplates

import (
	"context"
	"errors"
	"net/http"

	"uuid"

	"github.com/go-chi/chi/v5"
)

// InstanceTemplateService manages instance templates: templates without a creator that every user can read
// and only administrators can change.
type InstanceTemplateService interface {
	GetRecommended(ctx context.Context) ([]*BoardTemplateFull, error)
	CreateInstanceTemplate(ctx context.Context, body InstanceTemplateRequest) (*BoardTemplateFull, error)
	ReplaceInstanceTemplate(ctx context.Context, id uuid.UUID, body InstanceTemplateRequest) (*BoardTemplateFull, error)
	DeleteInstanceTemplate(ctx context.Context, id uuid.UUID) error
}

func NewInstanceTemplateService(db BoardTemplateDatabase) InstanceTemplateService {
	service := new(Service)
	service.database = db
	return service
}

func (service *Service) GetRecommended(_ context.Context) ([]*BoardTemplateFull, error) {
	return nil, errors.New("not implemented")
}

func (service *Service) CreateInstanceTemplate(_ context.Context, _ InstanceTemplateRequest) (*BoardTemplateFull, error) {
	return nil, errors.New("not implemented")
}

func (service *Service) ReplaceInstanceTemplate(_ context.Context, _ uuid.UUID, _ InstanceTemplateRequest) (*BoardTemplateFull, error) {
	return nil, errors.New("not implemented")
}

func (service *Service) DeleteInstanceTemplate(_ context.Context, _ uuid.UUID) error {
	return errors.New("not implemented")
}

// NewRecommendedTemplatesRouter serves the instance templates read-only (GET /) for every signed-in user.
func NewRecommendedTemplatesRouter(service InstanceTemplateService) chi.Router {
	router := chi.NewRouter()
	router.Get("/", notImplemented)
	return router
}

// NewAdminTemplatesRouter serves create, list, replace and delete of instance templates. Authorization is added by the caller.
func NewAdminTemplatesRouter(service InstanceTemplateService) chi.Router {
	router := chi.NewRouter()
	router.HandleFunc("/*", notImplemented)
	router.HandleFunc("/", notImplemented)
	return router
}

func notImplemented(w http.ResponseWriter, _ *http.Request) {
	http.Error(w, "not implemented", http.StatusNotImplemented)
}
