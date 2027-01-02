// Package say holds the few sentences the engine itself says to the person, in their language.
// Everything else she says comes from her runs.
package say

import (
	"fmt"
	"time"
)

var table = map[string]map[string]string{
	"en": {
		"general":                 "General",
		"turn_failed":             "I couldn't answer you (%s). Try again in a moment.",
		"claude_too_old":          "I couldn't answer you: Claude Code %s is older than %s, the oldest version tested, and I don't start on it. Run `claude update`, then write to me again.",
		"you_terminal":            "You, in the terminal",
		"you_in_door":             "You, in %s",
		"her_terminal":            "In the terminal",
		"conv_alert":              "Our conversations cost %.2f $ today (estimated), beyond your %.2f $ threshold. I keep answering you.",
		"stranger":                "Someone else wrote to me through %s. Nothing was passed on; what they wrote is in the outside journal (assistant journal --outside).",
		"no_longer_waiting":       "This card is no longer waiting: nothing was done.",
		"left_over":               "Since this update I work as a Claude conversation: no more cards before what I do for you, and no more settings to keep me in. These files are no longer read, and stay where they are: %s. %d card(s) that were waiting are no longer valid: ask me again what you still want.",
		"yes":                     "Yes",
		"no":                      "No",
		"busy":                    "The thread \"%s\" is in an exchange elsewhere: wait for it to finish.",
		"since":                   "What she wrote to you in this thread since last time:",
		"open":                    "Open",
		"late":                    " (late)",
		"improve_issues_kept":     "%d draft issue(s) about the engine kept on your computer: assistant improve",
		"improve_issues_refused":  "%d draft issue(s) refused by the engine: not well formed, or too many.",
		"improve_proposals_below": "%d proposal(s) below, each to mark kept or not for you, so that improving never proposes it again. Where there are no buttons: assistant improve",
		"improve_proposal_label":  "Improving proposes · from outside",
		"improve_label":           "Improving · from outside",
		"improve_kept_button":     "Kept",
		"improve_refused_button":  "Not for me",
		"improve_kept":            "Kept: improving will not propose it again, and may build on it.",
		"improve_refused":         "Not for you: improving will not propose it again.",
		"agent_label":             "The agent of %s",
		"agent_started":           "Started the agent of %s (%s):",
		"agent_state":             "The agent of %s: %s",
		"agent_busy":              "The agent of %s is still working; answer it once it has written to you.",
		"event_ci_failed":         "the CI failed on %s (run %d)",
		"event_changes_requested": "a review asks for changes on request %d (%s)",
		"event_started":           "%s: %s, %s. I started an agent with your standing instruction: %s.",
		"event_cooldown":          "%s: %s, %s. No agent: one started less than an hour ago on this project.",
		"event_failed":            "%s: %s. The agent could not start: %v",
	},
	"fr": {
		"general":                 "Général",
		"turn_failed":             "Je n'ai pas pu te répondre (%s). Réessaie dans un moment.",
		"claude_too_old":          "Je n'ai pas pu te répondre : Claude Code %s est plus ancien que %s, la plus ancienne version testée, et je ne démarre pas dessus. Lance `claude update`, puis réécris-moi.",
		"you_terminal":            "Toi, dans le terminal",
		"you_in_door":             "Toi, dans %s",
		"her_terminal":            "Dans le terminal",
		"conv_alert":              "Nos conversations ont coûté %.2f $ aujourd'hui (estimation), au-delà de ton seuil de %.2f $. Je continue à te répondre.",
		"stranger":                "Quelqu'un d'autre m'a écrit par %s. Rien n'a été transmis ; ce qu'il a écrit est dans le journal du dehors (assistant journal --outside).",
		"no_longer_waiting":       "Cette carte n'attend plus : rien n'a été fait.",
		"left_over":               "Depuis cette mise à jour, je travaille comme une conversation Claude : plus de carte avant ce que je fais pour toi, plus de réglages pour me brider. Ces fichiers ne sont plus lus et restent où ils sont : %s. %d carte(s) qui attendaient ne sont plus valables : redemande-moi ce que tu veux encore.",
		"yes":                     "Oui",
		"no":                      "Non",
		"busy":                    "Le fil « %s » est dans un échange ailleurs : attends qu'il se termine.",
		"since":                   "Ce qu'elle t'a écrit dans ce fil depuis la dernière fois :",
		"open":                    "Ouvrir",
		"late":                    " (en retard)",
		"improve_issues_kept":     "%d brouillon(s) d'issue sur le moteur gardé(s) sur ton ordinateur : assistant improve",
		"improve_issues_refused":  "%d brouillon(s) d'issue refusé(s) par le moteur : mal formé(s), ou trop nombreux.",
		"improve_proposals_below": "%d proposition(s) ci-dessous, chacune à marquer retenue ou pas pour toi, pour que l'amélioration ne la propose plus. Là où il n'y a pas de boutons : assistant improve",
		"improve_proposal_label":  "L'amélioration propose · du dehors",
		"improve_label":           "L'amélioration · du dehors",
		"improve_kept_button":     "Retenue",
		"improve_refused_button":  "Pas pour moi",
		"improve_kept":            "Retenue : l'amélioration ne la proposera plus, et pourra s'appuyer dessus.",
		"improve_refused":         "Pas pour toi : l'amélioration ne la proposera plus.",
		"agent_label":             "L'agent de %s",
		"agent_started":           "Agent de %s lancé (%s) :",
		"agent_state":             "L'agent de %s : %s",
		"agent_busy":              "L'agent de %s travaille encore ; réponds-lui quand il t'aura écrit.",
		"event_ci_failed":         "la CI a échoué sur %s (exécution %d)",
		"event_changes_requested": "une relecture demande des changements sur la demande %d (%s)",
		"event_started":           "%s : %s, %s. J'ai lancé un agent avec ta consigne permanente : %s.",
		"event_cooldown":          "%s : %s, %s. Pas d'agent : un autre a été lancé il y a moins d'une heure sur ce projet.",
		"event_failed":            "%s : %s. L'agent n'a pas pu partir : %v",
	},
}

// Say returns the sentence key in lang (English when the language has none), filled with args.
func Say(lang, key string, args ...any) string {
	t, ok := table[lang]
	if !ok {
		t = table["en"]
	}
	s, ok := t[key]
	if !ok {
		s = table["en"][key]
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

// When writes a time for a prompt, in English: the prompts are in English.
func When(t time.Time) string { return t.Format("Monday 2 January 2006, 15:04") }
