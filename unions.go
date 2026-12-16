package schwab

// Not generated. Readers for the two unions the spec gives no discriminator.
// The others (SecuritiesAccount, AccountsInstrument, TransactionInstrument)
// have one: use their generated ValueByDiscriminator.

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Contracts returns the contracts at one strike, whichever shape Schwab sent:
// an array (every response recorded so far) or a single contract object.
func (t OptionContract) Contracts() ([]OptionContractObject, error) {
	raw, err := t.MarshalJSON()
	if err != nil {
		return nil, err
	}
	if b := bytes.TrimSpace(raw); len(b) > 0 && b[0] == '[' {
		return t.AsOptionContractList()
	}
	one, err := t.AsOptionContractObject()
	if err != nil {
		return nil, err
	}
	return []OptionContractObject{one}, nil
}

// Value returns the quote as its typed member, chosen by its assetMainType:
// EquityResponse, OptionResponse, ForexResponse, FutureResponse,
// FutureOptionResponse, IndexResponse or MutualFundResponse. An entry
// without an assetMainType is the QuoteError Schwab puts in place of a symbol
// it does not know. An assetMainType not in that list is an error.
func (t QuoteResponseObject) Value() (any, error) {
	raw, err := t.MarshalJSON()
	if err != nil {
		return nil, err
	}
	var head struct {
		AssetMainType *string `json:"assetMainType"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil, err
	}
	if head.AssetMainType == nil {
		return t.AsQuoteError()
	}
	switch *head.AssetMainType {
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
	return nil, fmt.Errorf("schwab: quote with unknown assetMainType %q", *head.AssetMainType)
}
