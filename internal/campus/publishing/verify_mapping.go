package publishing

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"reflect"

	es "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
)

// VerifyMapping requires a concrete index and checks the fields used by
// publishing and retrieval. It does not create or update mappings.
func (s *ElasticsearchStore) VerifyMapping(ctx context.Context) error {
	response, err := s.client.Do(ctx, es.Request{Method: http.MethodGet, Path: "/" + url.PathEscape(s.index) + "/_mapping"})
	if err != nil {
		return fmt.Errorf("%w: read Campus index mapping", ErrUnavailable)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: read Campus index mapping: HTTP %d", ErrIndexValidation, response.StatusCode)
	}
	var indexes map[string]struct {
		Mappings struct {
			Properties map[string]any `json:"properties"`
		} `json:"mappings"`
	}
	if err := decodeElasticsearchJSON(response.Body, &indexes); err != nil || len(indexes) != 1 {
		return fmt.Errorf("%w: expected a single concrete Campus index mapping", ErrIndexValidation)
	}
	actual, ok := indexes[s.index]
	if !ok {
		return fmt.Errorf("%w: configured Campus index must be a concrete index", ErrIndexValidation)
	}
	for field, expected := range s.campusIndexProperties() {
		if !mappingContains(actual.Mappings.Properties[field], expected) {
			return fmt.Errorf("%w: Campus field %s does not match the configured mapping", ErrIndexValidation, field)
		}
	}
	return nil
}

func mappingContains(actual, expected any) bool {
	var fields map[string]any
	switch value := expected.(type) {
	case map[string]any:
		fields = value
	case map[string]string:
		fields = make(map[string]any, len(value))
		for key, property := range value {
			fields[key] = property
		}
	case int:
		return actual == float64(value)
	default:
		return reflect.DeepEqual(actual, expected)
	}
	values, ok := actual.(map[string]any)
	if !ok {
		return false
	}
	for key, value := range fields {
		property, present := values[key]
		// Elasticsearch can omit these defaults from GET _mapping.
		if !present && key == "type" && value == "object" {
			if _, isObject := values["properties"].(map[string]any); isObject {
				continue
			}
		}
		if !present && value == true && (key == "dynamic" || key == "index") {
			continue
		}
		if key == "dynamic" && property == "true" && value == true {
			continue
		}
		if !present || !mappingContains(property, value) {
			return false
		}
	}
	return true
}
