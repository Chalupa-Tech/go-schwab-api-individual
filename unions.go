package schwab

// Not generated. Readers for the two unions the spec gives no discriminator.
// The others (SecuritiesAccount, AccountsInstrument, TransactionInstrument)
// have one: use their generated ValueByDiscriminator.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

// Contracts returns every contract at one strike, whichever shape Schwab
// sent: an array (every response recorded so far) or a single contract
// object. A strike that is null, or holds a null contract, is an error.
//
// A contract field whose value does not decode into its type is nil, and the
// rest of the contract is kept: Schwab has sent a price as the string "NaN"
// (phase 42's probe), which no float64 holds, and that must not cost the
// strike's other contracts or the contract's other fields. Every other field
// of such a contract decodes as it would have.
func (t OptionContract) Contracts() ([]OptionContractObject, error) {
	raw, err := t.MarshalJSON()
	if err != nil {
		return nil, err
	}
	raw = bytes.TrimSpace(raw)
	var items []json.RawMessage
	if len(raw) > 0 && raw[0] == '[' {
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, err
		}
	} else {
		items = []json.RawMessage{raw}
	}
	out := make([]OptionContractObject, 0, len(items))
	for i, item := range items {
		o, err := contract(item)
		if err != nil {
			return nil, fmt.Errorf("schwab: contract %d of the strike: %w", i, err)
		}
		out = append(out, o)
	}
	return out, nil
}

// contract decodes one contract, field by field when it does not decode
// whole.
func contract(item json.RawMessage) (OptionContractObject, error) {
	var o OptionContractObject
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(item, &fields); err != nil || fields == nil {
		return o, errors.New("not a contract object")
	}
	if json.Unmarshal(item, &o) == nil {
		return o, nil
	}
	o = OptionContractObject{}
	v := reflect.ValueOf(&o).Elem()
	for i := 0; i < v.NumField(); i++ {
		name, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("json"), ",")
		value, ok := fields[name]
		if !ok || name == "" || name == "-" {
			continue
		}
		into := reflect.New(v.Field(i).Type())
		if json.Unmarshal(value, into.Interface()) == nil {
			v.Field(i).Set(into.Elem())
		}
	}
	return o, nil
}

// Value returns the quote as its typed member, chosen by its assetMainType:
// EquityResponse, OptionResponse, ForexResponse, FutureResponse,
// FutureOptionResponse, IndexResponse or MutualFundResponse. An entry
// without an assetMainType is the QuoteError Schwab puts in place of a symbol
// it does not know, and must name one (invalidSymbols, invalidCusips or
// invalidSSIDs). Anything else (null, an entry with neither, an
// assetMainType not in that list) is an error.
func (t QuoteResponseObject) Value() (any, error) {
	raw, err := t.MarshalJSON()
	if err != nil {
		return nil, err
	}
	var head map[string]json.RawMessage
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil, err
	}
	if head == nil {
		return nil, errors.New("schwab: the quote is null")
	}
	var assetMainType *string
	if err := json.Unmarshal(head["assetMainType"], &assetMainType); head["assetMainType"] != nil && err != nil {
		return nil, fmt.Errorf("schwab: assetMainType: %w", err)
	}
	if assetMainType == nil {
		q, err := t.AsQuoteError()
		if err != nil {
			return nil, err
		}
		if (q.InvalidSymbols == nil || len(*q.InvalidSymbols) == 0) && (q.InvalidCusips == nil || len(*q.InvalidCusips) == 0) && (q.InvalidSSIDs == nil || len(*q.InvalidSSIDs) == 0) {
			return nil, errors.New("schwab: a quote with no assetMainType and no invalid symbol, CUSIP or SSID")
		}
		return q, nil
	}
	switch *assetMainType {
	case "EQUITY":
		return t.AsEquityResponse()
	case "OPTION":
		return t.AsOptionResponse()
	case "FOREX":
		return t.AsForexResponse()
	case "FUTURE":
		return t.AsFutureResponse()
	case "FUTURE_OPTION":
		return t.AsFutureOptionResponse()
	case "INDEX":
		return t.AsIndexResponse()
	case "MUTUAL_FUND":
		return t.AsMutualFundResponse()
	}
	return nil, fmt.Errorf("schwab: quote with unknown assetMainType %q", *assetMainType)
}
