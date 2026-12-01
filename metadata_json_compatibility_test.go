package dalgo2postgrest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"testing"
)

// legacyOrderedProperties is the pre-migration token/value oracle. Keep its
// decoder independent from the production custom unmarshaler.
func legacyOrderedProperties(data []byte) (orderedProperties, error) {
	var p orderedProperties
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return p, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	token, err := decoder.Token()
	if err != nil {
		return p, err
	}
	if token != json.Delim('{') {
		return p, errors.New("postgrest: OpenAPI properties must be an object")
	}
	p.values = make(map[string]openAPIProperty)
	for decoder.More() {
		token, err = decoder.Token()
		if err != nil {
			return p, err
		}
		key, ok := token.(string)
		if !ok {
			return p, errors.New("postgrest: OpenAPI property name must be a string")
		}
		var raw json.RawMessage
		if err = decoder.Decode(&raw); err != nil {
			return p, err
		}
		var property openAPIProperty
		if err = json.Unmarshal(raw, &property); err != nil {
			return p, err
		}
		p.keys = append(p.keys, key)
		p.values[key] = property
	}
	token, err = decoder.Token()
	if err != nil {
		return p, err
	}
	if token != json.Delim('}') {
		return p, errors.New("postgrest: OpenAPI properties object is not closed")
	}
	return p, nil
}

func TestMetadataPropertiesPreserveLegacyOrderValuesAndErrors(t *testing.T) {
	t.Parallel()
	fixtures := map[string][]byte{
		"order_duplicates_and_merge":    []byte(`{"z":{"type":"string"},"a":{"type":"integer","maxLength":9007199254740993},"z":{"format":"text"}}`),
		"case_and_unknown":              []byte(`{"field":{"TYPE":"array","ITEMS":{"TYPE":"string"},"unknown":1e999}}`),
		"null_properties":               []byte(`null`),
		"null_field":                    []byte(`{"field":null}`),
		"unicode":                       []byte("{\"café\":{\"description\":\"\xff & < >\"}}"),
		"surrogate":                     []byte(`{"field":{"description":"\ud800"}}`),
		"empty":                         []byte(`{}`),
		"nonobject":                     []byte(`[]`),
		"wrong_type":                    []byte(`{"field":{"maxLength":"long"}}`),
		"overflow":                      []byte(`{"field":{"maxLength":18446744073709551615}}`),
		"malformed":                     []byte(`{"field": }`),
		"top_number_overflow":           []byte(`1e999`),
		"top_string":                    []byte(`"field"`),
		"empty_input":                   []byte(``),
		"missing_colon":                 []byte(`{"field" {}}`),
		"missing_comma":                 []byte(`{"a":{} "b":{}}`),
		"invalid_key":                   []byte(`{1:{}}`),
		"wrong_close":                   []byte(`{"a":{}]`),
		"trailing_separator":            []byte(`{"a":{} ,`),
		"trailing_separator_whitespace": []byte("{\"a\":{} , \n\t"),

		"incomplete_key":        []byte(`{"a`),
		"incomplete_value":      []byte(`{"a":{"type":`),
		"nested_duplicate_null": []byte(`{"a":{"type":"string","type":null,"maxLength":5,"maxLength":null,"items":{"type":"integer"},"items":{"format":"int64"}}}`),

		"truncated": []byte(`{"field":{"type":"string"}`),
	}
	for name, body := range fixtures {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want, wantErr := legacyOrderedProperties(body)
			var got orderedProperties
			err := got.UnmarshalJSON(body)
			if wantErr != nil {
				if !reflect.DeepEqual(err, wantErr) {
					t.Fatalf("legacy error mismatch: got %v want %v", err, wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("legacy order/value mismatch: got %#v want %#v", got, want)
			}
		})
	}
}

func TestMetadataDocumentPreservesLegacyAcceptedForms(t *testing.T) {
	fixtures := map[string]string{
		"legacy_case_duplicates_raw": `{"SWAGGER":"1.0","swagger":"2.0","DEFINITIONS":{},"PATHS":{"/items":{"value":9007199254740993,"text":"<raw>&"}}}`,
		"components_and_nulls":       `{"openapi":"3.0.0","definitions":null,"components":{"schemas":{}},"paths":null}`,
		"unknown_overflow":           `{"swagger":"2.0","unknown":1e999}`,
	}
	for name, body := range fixtures {
		t.Run(name, func(t *testing.T) {
			var want openAPIDocument
			if err := json.Unmarshal([]byte(body), &want); err != nil {
				t.Fatal(err)
			}
			db := newTestDB(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, body) })
			got, err := db.db.fetchOpenAPIDocument(context.Background(), "compatibility")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(*got, want) {
				t.Fatalf("legacy document mismatch: got %#v want %#v", *got, want)
			}
		})
	}
}
