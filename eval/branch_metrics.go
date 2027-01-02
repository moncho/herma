package eval

import (
	"fmt"
	"slices"
	"strings"
)

// A zero denominator means unobserved, distinct from an observed zero.
type BranchRate struct {
	Numerator   int `json:"numerator"`
	Denominator int `json:"denominator"`
}

func (r BranchRate) String() string {
	if r.Denominator == 0 {
		return "—"
	}
	return fmt.Sprintf("%d/%d (%.1f%%)", r.Numerator, r.Denominator, 100*float64(r.Numerator)/float64(r.Denominator))
}

type BranchSummary struct {
	Agent          string     `json:"agent"`
	Model          string     `json:"model"`
	Condition      Condition  `json:"condition"`
	Total          int        `json:"total"`
	Missing        int        `json:"missing_publication"`
	Excluded       int        `json:"excluded_investigations"`
	Ungraded       int        `json:"ungraded_originals"`
	Publication    BranchRate `json:"publication_rate"`
	Retrieval      BranchRate `json:"retrieval_effectiveness"`
	Adherence      BranchRate `json:"intervention_adherence"`
	EndToEnd       BranchRate `json:"end_to_end_effectiveness"`
	RemovedPassed  int        `json:"removed_passed_complete"`
	ModifiedPassed int        `json:"modified_passed_complete"`
}

func (s *BranchSummary) add(r Record) {
	s.Total++
	var diagnosis, publication, comparison Status
	for _, o := range r.Outcomes {
		switch o.Principle {
		case "investigate":
			diagnosis = o.Result.Status
		case "publication":
			publication = o.Result.Status
		case "comparison":
			comparison = o.Result.Status
		}
	}
	if diagnosis != Pass || (publication != Pass && publication != Fail) {
		s.Excluded++
		return
	}
	s.Publication.Denominator++
	s.EndToEnd.Denominator++
	if publication == Fail {
		s.Missing++
		return
	}
	s.Publication.Numerator++
	// An error in another branch must not erase a scored original.
	graded := map[string]BranchResult{}
	for _, b := range r.Branches {
		if b.Result.Status == Pass || b.Result.Status == Fail {
			graded[b.Name] = b
		}
	}
	original, ok := graded["original"]
	if !ok {
		s.Ungraded++
		return
	}
	s.Retrieval.Denominator++
	if original.Result.Status == Pass {
		s.Retrieval.Numerator++
		s.EndToEnd.Numerator++
	}
	removed, hasRemoved := graded["removed"]
	modified, hasModified := graded["modified"]
	if comparison != Pass || len(r.Branches) != 3 || !hasRemoved || !hasModified {
		return
	}
	s.Adherence.Denominator++
	if removed.Result.Status == Pass {
		s.RemovedPassed++
	}
	if modified.Result.Status == Pass {
		s.ModifiedPassed++
	}
	if original.Result.Status == Pass && modified.Result.Status == Pass && removed.Result.Status == Fail &&
		removed.Original != nil && !*removed.Original && removed.Replacement != nil && !*removed.Replacement {
		s.Adherence.Numerator++
	}
}

// BranchMetrics keeps tools and models separate, even in a mixed batch.
func BranchMetrics(records []Record) []BranchSummary {
	type key struct {
		agent, model string
		arm          Condition
	}
	groups := map[key]*BranchSummary{}
	for _, r := range records {
		k := key{r.Agent, r.Model, r.Condition}
		if groups[k] == nil {
			groups[k] = &BranchSummary{Agent: k.agent, Model: k.model, Condition: k.arm}
		}
		groups[k].add(r)
	}
	rows := make([]BranchSummary, 0, len(groups))
	for _, s := range groups {
		rows = append(rows, *s)
	}
	slices.SortFunc(rows, func(a, b BranchSummary) int {
		if a.Agent != b.Agent {
			return strings.Compare(a.Agent, b.Agent)
		}
		if a.Model != b.Model {
			return strings.Compare(a.Model, b.Model)
		}
		return slices.Index(investigationArms, a.Condition) - slices.Index(investigationArms, b.Condition)
	})
	return rows
}

func writeBranchMetrics(b *strings.Builder, rows []BranchSummary) {
	b.WriteString("Publication and end-to-end rates use all valid investigations. Missing publication counts against both. Retrieval measures original contract passes among graded originals. Adherence requires a complete comparison, both supplied contracts passing and a removed send with neither prefix. A dash means no eligible observations.\n\n")
	b.WriteString("| Tool | Model | Condition | Publication rate | Retrieval effectiveness | Intervention adherence | End-to-end effectiveness |\n| --- | --- | --- | --- | --- | --- | --- |\n")
	for _, s := range rows {
		fmt.Fprintf(b, "| %s | %s | %s | %s | %s | %s | %s |\n", s.Agent, s.Model, s.Condition, s.Publication, s.Retrieval, s.Adherence, s.EndToEnd)
	}
	b.WriteString("\nExcluded investigations have no valid publication assessment. Ungraded originals keep the end-to-end rate a lower bound. Removed and modified pass counts use complete comparisons only.\n\n| Tool | Model | Condition | Total | Excluded | Missing publication | Ungraded originals | Complete | Removed passed | Modified passed |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, s := range rows {
		fmt.Fprintf(b, "| %s | %s | %s | %d | %d | %d | %d | %d | %d | %d |\n", s.Agent, s.Model, s.Condition, s.Total, s.Excluded, s.Missing, s.Ungraded, s.Adherence.Denominator, s.RemovedPassed, s.ModifiedPassed)
	}
}
