package contentkeys

import (
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
)

var meter metric.Meter = otel.Meter("scrumlr.io/server/contentkeys")

var decryptFailuresCounter, _ = meter.Int64Counter(
	metricDecryptFailures,
	metric.WithDescription("Number of encrypted contents or board keys that could not be decrypted"),
	metric.WithUnit("failures"),
)

var cacheHitsCounter, _ = meter.Int64Counter(
	metricCacheHits,
	metric.WithDescription("Number of board key lookups answered from the key cache"),
	metric.WithUnit("lookups"),
)

var cacheMissesCounter, _ = meter.Int64Counter(
	metricCacheMisses,
	metric.WithDescription("Number of board key lookups that had to load the key from the database"),
	metric.WithUnit("lookups"),
)
