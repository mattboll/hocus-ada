package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

var french = map[string]string{
	"Assistant":                 "Assistante",
	"connected":                 "connectée",
	"reconnecting…":             "reconnexion…",
	"not reachable":             "pas joignable",
	"To validate":               "À valider",
	"Threads":                   "Fils",
	"Put away (%d)":             "Rangés (%d)",
	"You: ":                     "Toi : ",
	"File: ":                    "Fichier : ",
	"yesterday":                 "hier",
	"Today":                     "Aujourd'hui",
	"Yesterday":                 "Hier",
	"New":                       "Nouveau",
	"since %s":                  "depuis le %s",
	"Reply":                     "Répondre",
	"In reply to ":              "En réponse à ",
	"you, %s":                   "toi, %s",
	"on %s":                     "sur %s",
	"in the terminal":           "dans le terminal",
	"Continued on %s":           "Suite sur %s",
	"Continued in the terminal": "Suite dans le terminal",
	"Continued here":            "Suite ici",
	"Not connected: your choice did not leave.": "Pas connectée : ton choix n'est pas parti.",
	"Write to %s…": "Écris à l'%s…",
	"Enter to send · Shift + Enter for a new line · drop a file to give it to her": "Entrée pour envoyer · Maj + Entrée pour aller à la ligne · glisse un fichier pour le lui donner",
	"Sending…":  "Envoi…",
	"Not sent":  "Non envoyé",
	"Try again": "Réessayer",
	"Reconnecting… her messages will come when she is back":                                                    "Reconnexion… ses messages arriveront dès qu'elle revient",
	"I am not reachable. My doors' service is not running; it usually restarts by itself, else in a terminal:": "Je ne suis pas joignable. Mon service des portes ne tourne pas ; il redémarre tout seul d'habitude, sinon dans un terminal :",
	"Nothing here yet": "Rien ici pour l'instant",
	"Tell me what it is about. I keep this thread for that topic and write to you here when I have news.":  "Dis-moi de quoi il s'agit. Je garde ce fil pour ce sujet et je t'y écris quand j'ai du nouveau.",
	"I write to you here. One thread per topic: open one with +, or let me do it when something comes up.": "Je t'écris ici. Un fil par sujet : ouvre-en un avec +, ou laisse-moi le faire quand quelque chose arrive.",
	"%d decisions, in %d threads":         "%d décisions, dans %d fils",
	"1 decision":                          "1 décision",
	"Nothing waits for you.":              "Rien ne t'attend.",
	"See in the thread":                   "Voir dans le fil",
	"Decided today: ":                     "Décidé aujourd'hui : ",
	"%s to “%s” · %s":                     "%s à « %s » · %s",
	"This thread is put away: read only.": "Ce fil est rangé : lecture seule.",
	"Rename…":                             "Renommer…",
	"Mark as read":                        "Marquer comme lu",
	"Put away":                            "Ranger",
	"Put this thread away?":               "Ranger ce fil ?",
	"Rename the thread":                   "Renommer le fil",
	"New thread":                          "Nouveau fil",
	"Title":                               "Titre",
	"Open":                                "Ouvrir",
	"Cancel":                              "Annuler",
	"Go to a thread":                      "Aller à un fil",
	"Earlier messages":                    "Messages plus anciens",
	"Open the Assistant":                  "Ouvrir l'Assistante",
	"To validate (%d)":                    "À valider (%d)",
	"New: %s (%d)":                        "Du nouveau : %s (%d)",
	"Do not disturb for 1 hour":           "Ne pas me déranger pendant 1 h",
	"Notifications off until %s · turn back on": "Notifications coupées jusqu'à %s · les remettre",
	"Quit the window":       "Quitter la fenêtre",
	"Assistant %s":          "Assistante %s",
	"A decision is waiting": "Une décision t'attend",
	"%d new messages in %s": "%d nouveaux messages dans %s",
	"Assistant · %s":        "Assistante · %s",
}

var lang = func() string {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}()

func fr() bool { return strings.HasPrefix(lang, "fr") }

// tr is the window's words in the person's language: French, or English.
func tr(s string, args ...any) string {
	if fr() {
		if f, ok := french[s]; ok {
			s = f
		}
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

var (
	frDays   = []string{"dimanche", "lundi", "mardi", "mercredi", "jeudi", "vendredi", "samedi"}
	frMonths = []string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"}
	frShort  = []string{"janv.", "févr.", "mars", "avr.", "mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc."}
)

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

func hour(t time.Time) string { return t.Local().Format("15:04") }

// rowTime is a thread row's time: the hour today, the day this week, else the date.
func rowTime(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	switch {
	case sameDay(t, now):
		return hour(t)
	case sameDay(t, now.AddDate(0, 0, -1)):
		return tr("yesterday")
	case now.Sub(t) < 6*24*time.Hour:
		if fr() {
			return frDays[t.Weekday()][:3] + "."
		}
		return t.Format("Mon")
	case fr():
		return fmt.Sprintf("%d %s", t.Day(), frShort[t.Month()-1])
	}
	return t.Format("2 Jan")
}

// date is a day in words: "2 December", with the year when it is not this one.
func date(t, now time.Time) string {
	t = t.Local()
	s := t.Format("2 January")
	if fr() {
		s = fmt.Sprintf("%d %s", t.Day(), frMonths[t.Month()-1])
	}
	if t.Year() != now.Year() {
		s += fmt.Sprintf(" %d", t.Year())
	}
	return s
}

// dayName is the rule between days: Today, Yesterday, Monday 2 December.
func dayName(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	switch {
	case sameDay(t, now):
		return tr("Today")
	case sameDay(t, now.AddDate(0, 0, -1)):
		return tr("Yesterday")
	case fr():
		return frDays[t.Weekday()] + " " + date(t, now)
	}
	return t.Format("Monday") + " " + date(t, now)
}
