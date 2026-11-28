package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	ingextAPI "github.com/SecurityDo/ingext_api/api"
	"github.com/SecurityDo/ingext_api/model"
	"github.com/spf13/cobra"
)

var (
	eventwatchQuery    string
	eventwatchFrom     int64
	eventwatchTo       int64
	eventwatchName     string
	eventwatchDisabled bool
	eventwatchGroup    string
	eventwatchContent  string
	eventwatchRule     string
	eventwatchEvent    string
)

var eventwatchCmd = &cobra.Command{
	Use:   "eventwatch",
	Short: "EventWatch service",
}

var eventwatchSummarySearchCmd = &cobra.Command{
	Use:   "search_summary",
	Short: "Run summary search",
	RunE: func(cmd *cobra.Command, args []string) error {
		from, to := eventwatchFrom, eventwatchTo
		if from == 0 && to == 0 {
			now := time.Now().UnixMilli()
			to = now
			from = now - int64(time.Hour/time.Millisecond)
		}
		resp, err := AppAPI.SummarySearch(eventwatchQuery, from, to)
		if err != nil {
			return err
		}
		return printEventwatchHits(cmd, resp, "BehaviorSummary")
	},
}

var eventwatchTimelineSearchCmd = &cobra.Command{
	Use:   "search_timeline",
	Short: "Run timeline search (fsm_behavior_search)",
	RunE: func(cmd *cobra.Command, args []string) error {
		from, to := eventwatchFrom, eventwatchTo
		if from == 0 && to == 0 {
			now := time.Now().UnixMilli()
			to = now
			from = now - int64(time.Hour/time.Millisecond)
		}
		resp, err := AppAPI.TimelineSearch(eventwatchQuery, from, to)
		if err != nil {
			return err
		}
		return printEventwatchHits(cmd, resp, "BehaviorEvent")
	},
}

var eventwatchRuleSearchCmd = &cobra.Command{
	Use:   "search_rule",
	Short: "Run rule search (eventwatch_bucket_search)",
	RunE: func(cmd *cobra.Command, args []string) error {
		resp, err := AppAPI.RuleSearch(eventwatchQuery)
		if err != nil {
			return err
		}
		return printEventwatchHits(cmd, resp, "BehaviorRule")
	},
}

// --- EventWatch rule DAO commands (eventwatch_bucket_dao) ---

var eventwatchRuleListCmd = &cobra.Command{
	Use:   "rule_list",
	Short: "List eventwatch rules",
	RunE: func(cmd *cobra.Command, args []string) error {
		resp, err := AppAPI.ListRule()
		if err != nil {
			return err
		}
		if len(resp.Entries) == 0 {
			cmd.PrintErrln("No rules found.")
			return nil
		}
		for _, entry := range resp.Entries {
			state := "enabled"
			if entry.Disabled {
				state = "disabled"
			}
			cmd.Printf("Name: %s, Group: %s, State: %s\n", entry.Name, entry.Group, state)
		}
		return nil
	},
}

var eventwatchRuleGetCmd = &cobra.Command{
	Use:   "rule_get",
	Short: "Get a single eventwatch rule by name",
	RunE: func(cmd *cobra.Command, args []string) error {
		entry, err := AppAPI.GetRule(eventwatchName)
		if err != nil {
			return err
		}
		if entry == nil {
			cmd.PrintErrln("Rule not found.")
			return nil
		}
		b, err := json.MarshalIndent(entry, "", "  ")
		if err != nil {
			return err
		}
		cmd.Println(string(b))
		return nil
	},
}

var eventwatchRuleAddCmd = &cobra.Command{
	Use:   "rule_add",
	Short: "Add an eventwatch rule from a JSON definition",
	// Example usage:
	// 1. ingext eventwatch rule_add --content "@./rule.json"
	// 2. cat rule.json | ingext eventwatch rule_add --content -
	RunE: func(cmd *cobra.Command, args []string) error {
		entry, err := loadEventwatchRule(cmd)
		if err != nil {
			return err
		}
		if err := AppAPI.AddRule(entry); err != nil {
			return err
		}
		cmd.PrintErrf("Rule '%s' added successfully\n", entry.Name)
		return nil
	},
}

var eventwatchRuleUpdateCmd = &cobra.Command{
	Use:   "rule_update",
	Short: "Update an eventwatch rule from a JSON definition",
	// Example usage:
	// 1. ingext eventwatch rule_update --content "@./rule.json"
	// 2. cat rule.json | ingext eventwatch rule_update --content -
	RunE: func(cmd *cobra.Command, args []string) error {
		entry, err := loadEventwatchRule(cmd)
		if err != nil {
			return err
		}
		if err := AppAPI.UpdateRule(entry); err != nil {
			return err
		}
		cmd.PrintErrf("Rule '%s' updated successfully\n", entry.Name)
		return nil
	},
}

var eventwatchRuleTestCmd = &cobra.Command{
	Use:   "rule_test",
	Short: "Run an eventwatch rule against a sample event",
	Long: `Run one rule against one event, without deploying the rule or storing
anything it produces.

Exactly one of --name (a deployed rule) and --content (a rule JSON definition,
'@path' or '-' for stdin, the same as rule_add) says which rule to run, and
--event is the path to a JSON file holding one event object.

  ingext eventwatch rule_test --name AD_Event_Log_Cleared --event ./sample.json
  ingext eventwatch rule_test --content @./rule.json --event ./sample.json

A miss is a result, not a failure: it exits 0 with hit false. A hit only means
the rule's event selector matched -- a rule with no fields or behavior rule
configured hits without producing a signal or a behavior event.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		event, err := readProcessorInput(eventwatchEvent, "--event", cmd.InOrStdin())
		if err != nil {
			return err
		}
		if b := bytes.TrimSpace(event); len(b) == 0 || b[0] != '{' {
			return fmt.Errorf("%s must hold one event as a JSON object", eventwatchEvent)
		}

		var resp *ingextAPI.EventWatchRuleTestResult
		if eventwatchName != "" {
			resp, err = AppAPI.TestDeployedRule(eventwatchName, json.RawMessage(event))
		} else {
			var rule *model.EventWatchBucket
			if rule, err = loadEventwatchRule(cmd); err != nil {
				return err
			}
			resp, err = AppAPI.TestRule(rule, json.RawMessage(event))
		}
		if err != nil {
			return err
		}

		if resp.Hit {
			cmd.PrintErrln("hit")
		} else {
			cmd.PrintErrln("no hit")
		}
		signals, err := resp.DecodeSignals()
		if err != nil {
			return err
		}
		for _, signal := range signals {
			if strings.Count(signal.Signal, ":") >= 2 {
				// an aggregation line: {<key value>: <number>}, no key or count
				keys := make([]string, 0, len(signal.ValueMap))
				for k := range signal.ValueMap {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, k := range keys {
					cmd.PrintErrf("signal: %s key %s value %s\n", signal.Signal, k, signal.ValueMap[k])
				}
				continue
			}
			cmd.PrintErrf("signal: %s key %s count %d\n", signal.Signal, signal.Key, signal.Count)
		}
		if resp.BehaviorEvent != nil {
			be := resp.BehaviorEvent
			cmd.PrintErrf("behavior: %s (%s) key %s risk %d\n", be.BehaviorRule, be.Behavior, be.Key, be.RiskScore)
		}

		b, err := json.MarshalIndent(resp, "", "  ")
		if err != nil {
			return err
		}
		cmd.Println(string(b))
		return nil
	},
}

var eventwatchRuleToggleCmd = &cobra.Command{
	Use:   "rule_toggle",
	Short: "Toggle the disabled state of an eventwatch rule, or set it with --disabled",
	// Example usage:
	// 1. ingext eventwatch rule_toggle --name win_dpapi_domain_masterkey_backup_attempt --disabled=true
	// 2. ingext eventwatch rule_toggle --name <rule>   (flips whatever the state is)
	// Prefer --disabled: a bare toggle run twice, or against a rule someone else
	// already changed, ends in the opposite state.
	RunE: func(cmd *cobra.Command, args []string) error {
		if cmd.Flags().Changed("disabled") {
			changed, err := AppAPI.SetRuleDisabled(eventwatchName, eventwatchDisabled)
			if err != nil {
				return err
			}
			if !changed {
				cmd.PrintErrf("Rule '%s' already disabled=%v; nothing changed\n", eventwatchName, eventwatchDisabled)
				return nil
			}
			cmd.PrintErrf("Rule '%s' set to disabled=%v\n", eventwatchName, eventwatchDisabled)
			return nil
		}
		if err := AppAPI.ToggleRule(eventwatchName); err != nil {
			return err
		}
		cmd.PrintErrf("Rule '%s' toggled successfully\n", eventwatchName)
		return nil
	},
}

var eventwatchRuleDeleteCmd = &cobra.Command{
	Use:   "rule_delete",
	Short: "Delete an eventwatch rule by name",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := AppAPI.DeleteRule(eventwatchName); err != nil {
			return err
		}
		cmd.PrintErrf("Rule '%s' deleted successfully\n", eventwatchName)
		return nil
	},
}

var eventwatchGroupDeleteCmd = &cobra.Command{
	Use:   "group_delete",
	Short: "Delete an eventwatch rule group by name",
	RunE: func(cmd *cobra.Command, args []string) error {
		count, err := AppAPI.DeleteRuleGroup(eventwatchGroup)
		if err != nil {
			return err
		}
		cmd.PrintErrf("Group '%s' deleted successfully (%d rules)\n", eventwatchGroup, count)
		return nil
	},
}

// --- Behavior filter DAO commands (behavior_filter_dao) ---

var eventwatchFilterListCmd = &cobra.Command{
	Use:   "filter_list",
	Short: "List behavior filters",
	RunE: func(cmd *cobra.Command, args []string) error {
		entries, err := AppAPI.ListBehaviorFilter()
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			cmd.PrintErrln("No behavior filters found.")
			return nil
		}
		for _, entry := range entries {
			state := "enabled"
			if entry.Disabled {
				state = "disabled"
			}
			cmd.Printf("BehaviorRule: %s, Name: %s, Action: %s, State: %s\n",
				entry.BehaviorRule, entry.Name, entry.Action, state)
		}
		return nil
	},
}

var eventwatchFilterGetCmd = &cobra.Command{
	Use:   "filter_get",
	Short: "Get a single behavior filter by rule and name",
	RunE: func(cmd *cobra.Command, args []string) error {
		entry, err := AppAPI.GetBehaviorFilter(eventwatchRule, eventwatchName)
		if err != nil {
			return err
		}
		if entry == nil {
			cmd.PrintErrln("Behavior filter not found.")
			return nil
		}
		b, err := json.MarshalIndent(entry, "", "  ")
		if err != nil {
			return err
		}
		cmd.Println(string(b))
		return nil
	},
}

var eventwatchFilterAddCmd = &cobra.Command{
	Use:   "filter_add",
	Short: "Add a behavior filter from a JSON definition",
	// Example usage:
	// 1. ingext eventwatch filter_add --content "@./filter.json"
	// 2. cat filter.json | ingext eventwatch filter_add --content -
	RunE: func(cmd *cobra.Command, args []string) error {
		entry, err := loadBehaviorFilter(cmd)
		if err != nil {
			return err
		}
		if err := AppAPI.AddBehaviorFilter(entry); err != nil {
			return err
		}
		cmd.PrintErrf("Behavior filter '%s/%s' added successfully\n", entry.BehaviorRule, entry.Name)
		return nil
	},
}

var eventwatchFilterUpdateCmd = &cobra.Command{
	Use:   "filter_update",
	Short: "Update a behavior filter from a JSON definition",
	// Example usage:
	// 1. ingext eventwatch filter_update --content "@./filter.json"
	// 2. cat filter.json | ingext eventwatch filter_update --content -
	RunE: func(cmd *cobra.Command, args []string) error {
		entry, err := loadBehaviorFilter(cmd)
		if err != nil {
			return err
		}
		if err := AppAPI.UpdateBehaviorFilter(entry); err != nil {
			return err
		}
		cmd.PrintErrf("Behavior filter '%s/%s' updated successfully\n", entry.BehaviorRule, entry.Name)
		return nil
	},
}

var eventwatchFilterToggleCmd = &cobra.Command{
	Use:   "filter_toggle",
	Short: "Toggle the disabled state of a behavior filter",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := AppAPI.ToggleBehaviorFilter(eventwatchRule, eventwatchName); err != nil {
			return err
		}
		cmd.PrintErrf("Behavior filter '%s/%s' toggled successfully\n", eventwatchRule, eventwatchName)
		return nil
	},
}

var eventwatchFilterDeleteCmd = &cobra.Command{
	Use:   "filter_delete",
	Short: "Delete a behavior filter by rule and name",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := AppAPI.DeleteBehaviorFilter(eventwatchRule, eventwatchName); err != nil {
			return err
		}
		cmd.PrintErrf("Behavior filter '%s/%s' deleted successfully\n", eventwatchRule, eventwatchName)
		return nil
	},
}

// loadBehaviorFilter reads a BehaviorEventFilterT JSON definition from the
// --content flag, which accepts inline JSON, an "@path" file reference, or "-"
// for stdin.
func loadBehaviorFilter(cmd *cobra.Command) (*model.BehaviorEventFilterT, error) {
	raw, err := readEventwatchContent(cmd)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("filter content is empty")
	}

	var entry model.BehaviorEventFilterT
	if err := json.Unmarshal([]byte(raw), &entry); err != nil {
		return nil, fmt.Errorf("failed to parse filter JSON: %w", err)
	}
	if entry.Name == "" {
		return nil, fmt.Errorf("filter name field missing")
	}
	if entry.BehaviorRule == "" {
		return nil, fmt.Errorf("filter behaviorRule field missing")
	}
	return &entry, nil
}

// readEventwatchContent resolves the --content flag, which accepts inline JSON,
// an "@path" file reference, or "-" for stdin.
func readEventwatchContent(cmd *cobra.Command) (string, error) {
	switch {
	case eventwatchContent == "-":
		b, err := io.ReadAll(cmd.InOrStdin())
		if err != nil {
			return "", fmt.Errorf("failed to read from stdin: %w", err)
		}
		return string(b), nil
	case len(eventwatchContent) > 1 && eventwatchContent[0] == '@':
		filePath := eventwatchContent[1:]
		b, err := os.ReadFile(filePath)
		if err != nil {
			return "", fmt.Errorf("failed to read file '%s': %w", filePath, err)
		}
		return string(b), nil
	default:
		return eventwatchContent, nil
	}
}

// loadEventwatchRule reads an EventWatchBucket JSON definition from the --content
// flag, which accepts inline JSON, an "@path" file reference, or "-" for stdin.
func loadEventwatchRule(cmd *cobra.Command) (*model.EventWatchBucket, error) {
	raw, err := readEventwatchContent(cmd)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("rule content is empty")
	}

	var entry model.EventWatchBucket
	if err := json.Unmarshal([]byte(raw), &entry); err != nil {
		return nil, fmt.Errorf("failed to parse rule JSON: %w", err)
	}
	if entry.Name == "" {
		return nil, fmt.Errorf("rule name field missing")
	}
	return &entry, nil
}

func printEventwatchHits(cmd *cobra.Command, resp *model.ElasticSearchResult, sourceType string) error {
	if resp.Hits == nil || len(resp.Hits.Hits) == 0 {
		cmd.PrintErrln("No hits found.")
		return nil
	}
	for _, hit := range resp.Hits.Hits {
		switch sourceType {
		case "BehaviorSummary":
			var src model.BehaviorSummary
			if err := json.Unmarshal(hit.Source, &src); err != nil {
				cmd.PrintErrf("skip hit %s: invalid _source: %v\n", hit.ID, err)
				continue
			}
			cmd.Printf("Key: %s, RiskScore: %d\n", src.Key, src.RiskScore)
		case "BehaviorEvent":
			var src model.BehaviorEvent
			if err := json.Unmarshal(hit.Source, &src); err != nil {
				cmd.PrintErrf("skip hit %s: invalid _source: %v\n", hit.ID, err)
				continue
			}
			cmd.Printf("Key: %s, RiskScore: %d\n", src.Key, src.RiskScore)
		case "BehaviorRule":
			var src model.EventWatchBucket
			if err := json.Unmarshal(hit.Source, &src); err != nil {
				cmd.PrintErrf("skip hit %s: invalid _source: %v\n", hit.ID, err)
				continue
			}
			cmd.Printf("Name: %s, Group: %s, Repository: %s\n", src.Name, src.Group, src.Repository)
		default:
			cmd.PrintErrf("skip hit %s: unknown source type %q\n", hit.ID, sourceType)
		}
	}
	return nil
}

func init() {
	RootCmd.AddCommand(eventwatchCmd)
	eventwatchCmd.AddCommand(eventwatchSummarySearchCmd, eventwatchTimelineSearchCmd, eventwatchRuleSearchCmd)
	eventwatchCmd.AddCommand(
		eventwatchRuleListCmd,
		eventwatchRuleGetCmd,
		eventwatchRuleAddCmd,
		eventwatchRuleUpdateCmd,
		eventwatchRuleTestCmd,
		eventwatchRuleToggleCmd,
		eventwatchRuleDeleteCmd,
		eventwatchGroupDeleteCmd,
	)
	eventwatchCmd.AddCommand(
		eventwatchFilterListCmd,
		eventwatchFilterGetCmd,
		eventwatchFilterAddCmd,
		eventwatchFilterUpdateCmd,
		eventwatchFilterToggleCmd,
		eventwatchFilterDeleteCmd,
	)

	eventwatchSummarySearchCmd.Flags().StringVar(&eventwatchQuery, "query", "", "Search query")
	eventwatchSummarySearchCmd.Flags().Int64Var(&eventwatchFrom, "from", 0, "Range start (Unix ms); default: 1 hour ago")
	eventwatchSummarySearchCmd.Flags().Int64Var(&eventwatchTo, "to", 0, "Range end (Unix ms); default: now")

	eventwatchTimelineSearchCmd.Flags().StringVar(&eventwatchQuery, "query", "", "Search query")
	eventwatchTimelineSearchCmd.Flags().Int64Var(&eventwatchFrom, "from", 0, "Range start (Unix ms); default: 1 hour ago")
	eventwatchTimelineSearchCmd.Flags().Int64Var(&eventwatchTo, "to", 0, "Range end (Unix ms); default: now")

	eventwatchRuleSearchCmd.Flags().StringVar(&eventwatchQuery, "query", "", "Search query")

	eventwatchRuleGetCmd.Flags().StringVar(&eventwatchName, "name", "", "Rule name (empty returns the first rule)")

	eventwatchRuleAddCmd.Flags().StringVar(&eventwatchContent, "content", "", "Rule JSON, '@path' file, or '-' for stdin")
	_ = eventwatchRuleAddCmd.MarkFlagRequired("content")

	eventwatchRuleUpdateCmd.Flags().StringVar(&eventwatchContent, "content", "", "Rule JSON, '@path' file, or '-' for stdin")
	_ = eventwatchRuleUpdateCmd.MarkFlagRequired("content")

	eventwatchRuleTestCmd.Flags().StringVar(&eventwatchName, "name", "", "Name of a deployed rule to run")
	eventwatchRuleTestCmd.Flags().StringVar(&eventwatchContent, "content", "", "Rule JSON, '@path' file, or '-' for stdin, to run instead of a deployed rule")
	eventwatchRuleTestCmd.Flags().StringVar(&eventwatchEvent, "event", "", "Path to a JSON file holding one event object (use '-' for stdin)")
	eventwatchRuleTestCmd.MarkFlagsMutuallyExclusive("name", "content")
	eventwatchRuleTestCmd.MarkFlagsOneRequired("name", "content")
	_ = eventwatchRuleTestCmd.MarkFlagRequired("event")

	eventwatchRuleToggleCmd.Flags().StringVar(&eventwatchName, "name", "", "Rule name")
	eventwatchRuleToggleCmd.Flags().BoolVar(&eventwatchDisabled, "disabled", false, "State to leave the rule in (true disables, false enables); omit to flip")
	_ = eventwatchRuleToggleCmd.MarkFlagRequired("name")

	eventwatchRuleDeleteCmd.Flags().StringVar(&eventwatchName, "name", "", "Rule name")
	_ = eventwatchRuleDeleteCmd.MarkFlagRequired("name")

	eventwatchGroupDeleteCmd.Flags().StringVar(&eventwatchGroup, "group", "", "Rule group name")
	_ = eventwatchGroupDeleteCmd.MarkFlagRequired("group")

	for _, c := range []*cobra.Command{
		eventwatchFilterGetCmd,
		eventwatchFilterToggleCmd,
		eventwatchFilterDeleteCmd,
	} {
		c.Flags().StringVar(&eventwatchRule, "rule", "", "Behavior rule owning the filter ('*' for the all-rules filter)")
		c.Flags().StringVar(&eventwatchName, "name", "", "Filter name")
		_ = c.MarkFlagRequired("rule")
		_ = c.MarkFlagRequired("name")
	}

	eventwatchFilterAddCmd.Flags().StringVar(&eventwatchContent, "content", "", "Filter JSON, '@path' file, or '-' for stdin")
	_ = eventwatchFilterAddCmd.MarkFlagRequired("content")

	eventwatchFilterUpdateCmd.Flags().StringVar(&eventwatchContent, "content", "", "Filter JSON, '@path' file, or '-' for stdin")
	_ = eventwatchFilterUpdateCmd.MarkFlagRequired("content")
}
