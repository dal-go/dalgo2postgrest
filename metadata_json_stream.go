package dalgo2postgrest

import (
	"bytes"
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"reflect"
)

// jsontext owns stream state and tokenization. The small adapter retains the
// Token/More/Decode diagnostics of the ordered OpenAPI property reader.
func readMetadataToken(dec *jsontext.Decoder) (jsonv1.Token, error) {
	token, err := dec.ReadToken()
	if err != nil {
		// A separator can remain unread when the next property name is absent.
		// Only an unfinished token (not a trailing comma plus whitespace) has
		// the legacy Token unexpected-EOF diagnostic.
		pending := bytes.TrimSpace(dec.UnreadBuffer())
		if len(pending) > 0 && pending[0] == ',' {
			pending = bytes.TrimSpace(pending[1:])
		}
		if errors.Is(err, io.ErrUnexpectedEOF) && len(pending) > 0 {
			return nil, io.ErrUnexpectedEOF
		}
		return nil, metadataSyntaxError(dec, err)
	}
	switch token.Kind() {
	case '{', '}', '[', ']':
		return jsonv1.Delim(token.Kind()), nil
	case '"':
		return token.String(), nil
	case '0':
		number, err := token.Float()
		if err != nil {
			return nil, &jsonv1.UnmarshalTypeError{Value: "number " + token.String(), Type: reflect.TypeFor[float64](), Offset: dec.InputOffset()}
		}
		return number, nil
	case 't':
		return true, nil
	case 'f':
		return false, nil
	default:
		return nil, nil
	}
}

func metadataHasMore(dec *jsontext.Decoder) bool {
	switch dec.PeekKind() {
	case '}', ']', 0:
		return false
	default:
		return true
	}
}

func decodeMetadataRaw(dec *jsontext.Decoder, raw *jsonv1.RawMessage) error {
	value, err := dec.ReadValue()
	if err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return io.ErrUnexpectedEOF
		}
		return metadataSyntaxError(dec, err)
	}
	return json.Unmarshal(value, raw, jsonv1.DefaultOptionsV1())
}

func metadataSyntaxError(dec *jsontext.Decoder, err error) error {
	var syntax *jsontext.SyntacticError
	if !errors.As(err, &syntax) {
		return err
	}
	var discard jsonv1.RawMessage
	return json.UnmarshalDecode(dec, &discard, jsonv1.DefaultOptionsV1())
}
