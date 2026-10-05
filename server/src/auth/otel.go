package auth

import (
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
)

var tracer trace.Tracer = otel.Tracer("scrumlr.io/server/auth")

//var meter metric.Meter = otel.Meter("scrumlr.io/server/auth")
