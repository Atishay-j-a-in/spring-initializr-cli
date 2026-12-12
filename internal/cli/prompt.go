package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

var ErrCanceled = errors.New("operation canceled")

const rule = "----------------------------------------------------------------"

type Prompter struct {
	in    *bufio.Reader
	out   io.Writer
	theme Theme
}

func NewPrompter(in io.Reader, out io.Writer, theme Theme) *Prompter {
	return &Prompter{in: bufio.NewReader(in), out: out, theme: theme}
}

func PrintBanner(out io.Writer, theme Theme) {
	fmt.Fprintln(out, "")
	fmt.Fprintln(out, theme.Accent("+--------------------------------------------------------------+"))
	fmt.Fprintln(out, theme.Title("|                        SPRING CREATE                         |"))
	fmt.Fprintln(out, theme.Muted("|             A guided Spring Boot project setup               |"))
	fmt.Fprintln(out, theme.Accent("+--------------------------------------------------------------+"))
	fmt.Fprintln(out, "")
}

func PrintSection(out io.Writer, theme Theme, title string) {
	fmt.Fprintf(out, "\n%s\n%s\n", theme.Title(title), theme.Muted(rule))
}

func (p *Prompter) Text(label, defaultValue string, required bool) (string, error) {
	for {
		if defaultValue == "" {
			fmt.Fprintf(p.out, "%s %s: ", p.theme.Accent("?"), label)
		} else {
			fmt.Fprintf(p.out, "%s %s %s: ", p.theme.Accent("?"), label, p.theme.Muted("["+defaultValue+"]"))
		}
		value, err := p.read()
		if err != nil {
			return "", err
		}
		if value == "" {
			value = defaultValue
		}
		if required && value == "" {
			fmt.Fprintln(p.out, p.theme.Error("  ! A value is required."))
			continue
		}
		return value, nil
	}
}

func (p *Prompter) Choice(label string, choices []string, defaultIndex int) (int, error) {
	if len(choices) == 0 {
		return 0, errors.New("no choices available")
	}
	for {
		PrintSection(p.out, p.theme, label)
		for i, choice := range choices {
			marker := " "
			if i == defaultIndex {
				marker = "*"
			}
			fmt.Fprintf(p.out, "  %s [%d] %s\n", p.theme.Accent(marker), i+1, choice)
		}
		fmt.Fprintf(p.out, "%s Choose a number, or press Enter for [%d]: ", p.theme.Accent(">"), defaultIndex+1)
		value, err := p.read()
		if err != nil {
			return 0, err
		}
		if value == "" {
			return defaultIndex, nil
		}
		var n int
		if _, err := fmt.Sscanf(value, "%d", &n); err != nil || n < 1 || n > len(choices) {
			fmt.Fprintln(p.out, p.theme.Error("  ! Enter a number from the displayed list."))
			continue
		}
		return n - 1, nil
	}
}

// SearchItem is one option in a searchable multi-select list.
type SearchItem struct {
	Display     string
	Description string
	Search      string
}

// SearchAdd runs an iterative search-and-add prompt. The user searches by
// keywords, adds matches by number (or "a" for all), and submits an empty
// search to finish. A single match is added immediately. Selected indexes are
// returned in the order they were added.
func (p *Prompter) SearchAdd(items []SearchItem) ([]int, error) {
	if len(items) == 0 {
		return nil, nil
	}
	fmt.Fprintf(p.out, "  %s\n", p.theme.Muted(fmt.Sprintf("%d available. Search by name, id, description, or category.", len(items))))
	selected := make(map[int]bool)
	var order []int
	for {
		if len(order) == 0 {
			fmt.Fprintf(p.out, "  %s Selected: %s\n", p.theme.Accent("*"), p.theme.Muted("none"))
		} else {
			names := make([]string, len(order))
			for i, index := range order {
				names[i] = items[index].Display
			}
			fmt.Fprintf(p.out, "  %s Selected: %s\n", p.theme.Accent("*"), strings.Join(names, ", "))
		}
		fmt.Fprintf(p.out, "%s Search dependencies/enter ds to deselect, or press Enter when done: ", p.theme.Accent(">"))
		query, err := p.read()
		if err != nil {
			return nil, err
		}
		if query == "" {
			return order, nil
		}
		if strings.EqualFold(query, "ds") || strings.EqualFold(query, "deselect") {
			order, err = p.deselectItems(items, order, selected)
			if err != nil {
				return nil, err
			}
			continue
		}
		matches := matchItems(items, query)
		if len(matches) == 0 {
			fmt.Fprintln(p.out, p.theme.Warning(fmt.Sprintf("  ! No dependencies matched %q.", query)))
			continue
		}
		if len(matches) == 1 && !selected[matches[0]] {
			index := matches[0]
			selected[index] = true
			order = append(order, index)
			fmt.Fprintf(p.out, "  %s %s added.\n", p.theme.Accent("+"), items[index].Display)
			continue
		}
		for {
			for rank, index := range matches {
				marker := " "
				if selected[index] {
					marker = "*"
				}
				fmt.Fprintf(p.out, "  %s [%d] %s", p.theme.Accent(marker), rank+1, items[index].Display)
				if items[index].Description != "" {
					fmt.Fprintf(p.out, " %s", p.theme.Muted("- "+items[index].Description))
				}
				fmt.Fprintln(p.out)
			}
			fmt.Fprintf(p.out, "%s Add comma-separated numbers, 'a' for all, or press Enter to search again: ", p.theme.Accent(">"))
			value, err := p.read()
			if err != nil {
				return nil, err
			}
			if value == "" {
				break
			}
			picks := matches
			if !strings.EqualFold(value, "a") && !strings.EqualFold(value, "all") {
				ranks, err := parseNumberList(value, len(matches))
				if err != nil {
					fmt.Fprintln(p.out, p.theme.Error("  ! "+err.Error()))
					continue
				}
				picks = make([]int, len(ranks))
				for i, rank := range ranks {
					picks[i] = matches[rank]
				}
			}
			for _, index := range picks {
				if selected[index] {
					fmt.Fprintf(p.out, "  %s %s is already selected.\n", p.theme.Warning("!"), items[index].Display)
					continue
				}
				selected[index] = true
				order = append(order, index)
				fmt.Fprintf(p.out, "  %s %s added.\n", p.theme.Accent("+"), items[index].Display)
			}
			break
		}
	}
}

// deselectItems shows the current selection and removes the chosen entries,
// returning the updated selection order. The user returns to the search
// prompt after a removal or by submitting an empty line.
func (p *Prompter) deselectItems(items []SearchItem, order []int, selected map[int]bool) ([]int, error) {
	if len(order) == 0 {
		fmt.Fprintln(p.out, p.theme.Warning("  ! No dependencies selected."))
		return order, nil
	}
	for {
		for rank, index := range order {
			fmt.Fprintf(p.out, "  [%d] %s", rank+1, items[index].Display)
			if items[index].Description != "" {
				fmt.Fprintf(p.out, " %s", p.theme.Muted("- "+items[index].Description))
			}
			fmt.Fprintln(p.out)
		}
		fmt.Fprintf(p.out, "%s Enter comma-separated numbers to remove, or press Enter to go back: ", p.theme.Accent(">"))
		value, err := p.read()
		if err != nil {
			return nil, err
		}
		if value == "" {
			return order, nil
		}
		ranks, err := parseNumberList(value, len(order))
		if err != nil {
			fmt.Fprintln(p.out, p.theme.Error("  ! "+err.Error()))
			continue
		}
		remove := make(map[int]bool, len(ranks))
		for _, rank := range ranks {
			remove[rank] = true
		}
		remaining := make([]int, 0, len(order)-len(remove))
		for rank, index := range order {
			if remove[rank] {
				delete(selected, index)
				fmt.Fprintf(p.out, "  %s %s removed.\n", p.theme.Warning("-"), items[index].Display)
				continue
			}
			remaining = append(remaining, index)
		}
		return remaining, nil
	}
}

func matchItems(items []SearchItem, query string) []int {
	terms := strings.Fields(strings.ToLower(query))
	var matches []int
	for i, item := range items {
		matched := true
		for _, term := range terms {
			if !strings.Contains(item.Search, term) {
				matched = false
				break
			}
		}
		if matched {
			matches = append(matches, i)
		}
	}
	return matches
}

func parseNumberList(value string, max int) ([]int, error) {
	seen := make(map[int]bool)
	picks := make([]int, 0)
	for _, part := range strings.Split(value, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 1 || n > max || seen[n] {
			return nil, fmt.Errorf("enter unique numbers from 1 to %d, separated by commas", max)
		}
		seen[n] = true
		picks = append(picks, n-1)
	}
	return picks, nil
}

func (p *Prompter) Confirm(label string) (bool, error) {
	fmt.Fprintf(p.out, "%s %s %s: ", p.theme.Accent("?"), label, p.theme.Muted("[y/N]"))
	value, err := p.read()
	if err != nil {
		return false, err
	}
	return value == "y" || value == "yes", nil
}

func (p *Prompter) read() (string, error) {
	value, err := p.in.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	value = strings.TrimSpace(value)
	if value == "q" || value == "quit" {
		return "", ErrCanceled
	}
	if errors.Is(err, io.EOF) {
		if value != "" {
			return value, nil
		}
		return "", ErrCanceled
	}
	return value, nil
}

func IsInteractive(in io.Reader) bool {
	file, isFile := in.(osFile)
	if !isFile {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// osFile is satisfied by *os.File without importing terminal-specific packages.
type osFile interface {
	io.Reader
	Fd() uintptr
	Stat() (os.FileInfo, error)
}
