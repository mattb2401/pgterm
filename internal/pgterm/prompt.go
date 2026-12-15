package pgterm

import (
	"database/sql"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/c-bata/go-prompt"
)

type Prompt struct {
	DB *sql.DB
}

var currentPrompt *prompt.Prompt
var version, currentUser, currentDatabase string
var buffer []string

func (p *Prompt) New() {
	p.DB.QueryRow("SELECT current_user, current_database(), version()").Scan(&currentUser, &currentDatabase, &version)
	fmt.Print("\n")
	fmt.Println(fmt.Sprintf(`
Welcome to the PgTerm PostgresSQL CLI client.  Commands end with ;.
Your PostgreSQL user ID is %s
Server version: PostgreSQL %s

Copyright (c) 2025 Matt Sebuuma

This software includes open source components licensed under their respective terms.

Licensed under the MIT License.

Type 'help;' or '\h' for help.`, currentUser, extractPostgresVersion(version)))
	session.SetDatabase(currentDatabase)
	fmt.Print("\n\n")

	currentPrompt = prompt.New(p.executor, p.completer, prompt.OptionPrefix(fmt.Sprintf("pgterm [%s.%s]> ", session.GetDatabase(), session.GetSchema())),
		prompt.OptionParser(newKeyParser()),
		prompt.OptionPrefixTextColor(prompt.Green),
		prompt.OptionPreviewSuggestionTextColor(prompt.Blue),
		prompt.OptionSelectedSuggestionBGColor(prompt.LightGray),
		prompt.OptionSuggestionBGColor(prompt.DarkGray),
		prompt.OptionLivePrefix(func() (string, bool) {
			// Show different prefix if collecting multiline input
			if len(buffer) > 0 {
				return "... ", true
			}
			return fmt.Sprintf("pgterm [%s.%s]> ", session.GetDatabase(), session.GetSchema()), true
		}))
	currentPrompt.Run()
}

func (p *Prompt) completer(in prompt.Document) []prompt.Suggest {
	if len(buffer) > 0 {
		return nil
	}
	s := []prompt.Suggest{}
	return prompt.FilterHasPrefix(s, in.GetWordBeforeCursor(), true)
}

func (p *Prompt) executor(input string) {
	input = strings.TrimSpace(input)
	// ensure that all input has a termination at the end
	if len(input) > 0 {
		termination := input[len(input)-1:]
		if termination != ";" {
			fmt.Println("commands need to be terminated")
		} else {
			switch input {
			case "exit;", "quit;":
				p.DB.Close()
				fmt.Println("Goodbye!")
				os.Exit(0)
			case "help;":
				fmt.Println(helpString())
			case "":
				return
			default:
				trimmed := strings.TrimSpace(input)
				buffer = append(buffer, trimmed)
				if strings.HasSuffix(trimmed, ";") {
					full := strings.Join(buffer, " ")
					buffer = nil
					executor := Executor{
						DB: p.DB,
					}
					resp, promptResetRequired, err := executor.Execute(full)
					if err != nil {
						fmt.Println(err.Error())
					}
					fmt.Println(resp)
					if promptResetRequired {
						p.restartPrompt()
					}
				} else {
					return
				}
			}
		}
	}
}

func (p *Prompt) restartPrompt() {
	// Stop old prompt
	currentPrompt = prompt.New(p.executor, p.completer, prompt.OptionPrefix(fmt.Sprintf("pgterm [%s.%s]> ", session.GetDatabase(), session.GetSchema())),
		prompt.OptionParser(newKeyParser()),
		prompt.OptionPrefixTextColor(prompt.Green),
		prompt.OptionPreviewSuggestionTextColor(prompt.Blue),
		prompt.OptionSelectedSuggestionBGColor(prompt.LightGray),
		prompt.OptionSuggestionBGColor(prompt.DarkGray),
		prompt.OptionLivePrefix(func() (string, bool) {
			// Show different prefix if collecting multiline input
			if len(buffer) > 0 {
				return "... ", true
			}
			return fmt.Sprintf("pgterm [%s.%s]> ", session.GetDatabase(), session.GetSchema()), true
		}))
	currentPrompt.Run()
}

func extractPostgresVersion(input string) string {
	re := regexp.MustCompile(`PostgreSQL\s+(\d+\.\d+)`)
	match := re.FindStringSubmatch(input)
	if len(match) >= 2 {
		return match[1] // e.g., "16.3"
	}
	return ""
}

func askConfirmation(keyWord string) bool {
	fmt.Println(fmt.Sprintf("WARNING: Your %s statement has NO WHERE clause.", keyWord))
	answer := prompt.Input("Are you sure you want to continue? (yes/no): ", func(d prompt.Document) []prompt.Suggest {
		return []prompt.Suggest{}
	}, prompt.OptionParser(newKeyParser()))

	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "yes" || answer == "y"
}
