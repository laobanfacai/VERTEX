package db

// CompanyScopeRules returns the concrete scope rules of a company — the
// domains, nets, ICP numbers and keywords that make up its authorization
// boundary. A task scope row of kind=company only stores the company id, so
// anything that has to show the operator (or the agent) what a company
// actually covers has to expand it.
func (s *AssetStore) CompanyScopeRules(companyID int64) ([]ScopeCompanyRule, error) {
	rules, err := s.Companies().GetScope(companyID)
	if err != nil {
		return nil, err
	}
	out := make([]ScopeCompanyRule, 0, len(rules))
	for _, r := range rules {
		// Keep the value as the operator entered it (raw): the normalized column
		// is for matching, the raw one is what the operator typed and expects to
		// see back ("京 ICP 备 41 号", not the stripped "京icp备41号").
		value := r.Raw
		if value == "" {
			value = r.Value
			switch r.Kind {
			case "domain":
				value = r.Domain
			case "ip", "cidr":
				value = r.Net
			}
		}
		out = append(out, ScopeCompanyRule{Kind: r.Kind, Value: value})
	}
	return out, nil
}
