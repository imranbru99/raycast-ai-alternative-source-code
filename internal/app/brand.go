// Package app contains the product modules.
package app

import "github.com/imranbru99/raycast-ai-alternative-source-code/internal/platform"

// Brand is the product description used on every page.
var Brand = platform.Brand{
	Name: "Tabstop", Tagline: "Your text commands, one key away",
	Description: "Tabstop is a self-hosted command shelf for teams. Press one key, pick a command and get your text back cleaned, converted or rewritten. With snippets, links, reviews, versions and a command-line client.",
	Repo:        "https://github.com/imranbru99/raycast-ai-alternative-source-code",
	Features: []platform.Feature{
		{Icon: "search", Title: "A palette for the keyboard", Text: "One key opens it, a few letters find anything, Enter runs it. What you use most comes first. Screen readers and input methods for other languages were part of the design."},
		{Icon: "layers", Title: "Steps in a chain", Text: "Clean up, sort, filter, replace, convert JSON and CSV, change units, dates and time zones, calculate. Put up to twelve steps in one command. These steps need no language model."},
		{Icon: "chat", Title: "Ask a model where it helps", Text: "Add a step that asks the language model you connected. Your text goes along as material, apart from the instruction, and the result comes back for you to check."},
		{Icon: "list", Title: "Before and after", Text: "Your text stays as it is. Compare, copy the result, put it in place of the marked part, try again or go back."},
		{Icon: "file", Title: "Snippets that fill themselves", Text: "Write a reply once with places for a name, a date in three days or the text you marked. The cursor lands where you go on writing."},
		{Icon: "globe", Title: "Links with values", Text: "Open a search or a ticket with the right words in the address. Values are encoded and can never change the site that a link opens."},
		{Icon: "check", Title: "Reviewed before it is shared", Text: "Everybody has a shelf of their own. A command reaches the team after a manager has read it. Compare any two versions and bring an old one back."},
		{Icon: "code", Title: "The same commands in a terminal", Text: "A small client reads standard input and writes standard output, so your commands work in pipes and scripts."},
	},
	FAQ: []platform.QA{
		{Q: "Is this a launcher for my desktop?", A: "No. Tabstop is a web app and a command-line tool. It does not open programs, watch other windows or listen for a key outside the browser tab. Ctrl K works while Tabstop is in front."},
		{Q: "Do I need a language model?", A: "Not for most of it. Cleaning, sorting, converting, calculating, snippets, links, versions, reviews and the client work without one. Steps that ask a model say so, and tell you when none is connected."},
		{Q: "Can it read my clipboard?", A: "Only when you press Paste, and only if your browser allows it. Browsers do not let a page read the clipboard on its own, and that is a good thing. Ctrl V always works."},
		{Q: "What happens when my text contains a placeholder or an instruction?", A: "It stays text. Placeholders are filled once, from the command itself, so nothing inside your text is filled or run. For a model, your text is marked as material. Models can still make mistakes, so read the result."},
		{Q: "Who sees what I run?", A: "Only you can open your history in the app, and you can switch it off. Your own shelf is private too. Whoever runs the server can reach the database."},
		{Q: "Can a command run programs on the server?", A: "No. A command is a list of known steps for text. There is no step that runs a program, reads a file or opens an address."},
		{Q: "Is Tabstop the same as Raycast?", A: "No. It is an independent project with its own code and has no connection to Raycast."},
	},
	Plans: []platform.Plan{
		{Key: "free", Name: "Row", Blurb: "For one person and a few commands.", Limits: map[string]int64{"items": 40, "answers": 50, "seats": 2}, Perks: []string{"40 commands, snippets and links", "50 model answers a month", "2 seats", "Runs without a model are not counted"}},
		{Key: "board", Name: "Board", Blurb: "For teams that write every day.", Price: 900, Limits: map[string]int64{"items": 600, "answers": 2000, "seats": 15}, Perks: []string{"600 commands, snippets and links", "2,000 model answers a month", "15 seats", "Runs without a model are not counted"}},
		{Key: "desk", Name: "Whole desk", Blurb: "For companies with many teams.", Price: 6900, Limits: map[string]int64{"items": -1, "answers": -1, "seats": -1}, Perks: []string{"Unlimited commands, snippets and links", "Unlimited model answers", "Unlimited seats", "Runs without a model are not counted"}},
	},
	Nav: []platform.NavItem{
		{Href: "/app/shelf", Label: "Shelf", Icon: "layers", Min: "viewer"}, {Href: "/app/reviews", Label: "Reviews", Icon: "check", Min: "editor"}, {Href: "/app/history", Label: "History", Icon: "clock", Min: "viewer"}, {Href: "/app/housewords", Label: "House words", Icon: "book", Min: "viewer"}, {Href: "/app/presets", Label: "Presets", Icon: "chat", Min: "viewer"}, {Href: "/app/client", Label: "Command line", Icon: "code", Min: "viewer"}, {Href: "/app/port", Label: "Import and export", Icon: "share", Min: "viewer"},
	},
	Metrics: map[string]string{"answers": "model answers"},
	Post: platform.Post{Title: "Give your tricks a name", Summary: "Every team has knowledge that lives in one head.",
		Body: "Somebody knows how to turn the export into a clean list. Somebody else has the perfect reply to a difficult customer. When they are on holiday, both are on holiday.\n\nWhenever you do the same small thing for the third time, write it down as a command with a verb and a noun: “clean list”, “thank customer”, “open report”. Show it to one colleague. If they can use it without a question, it is ready to be shared.\n\nTabstop shows what a command does before it runs. That makes it easy to trust a trick you did not invent."},
	About:     []string{"Every team has somebody who knows the trick: how to turn the export into a clean list, how to phrase the difficult reply, which address opens the right report. The trick usually lives in one person's notes.", "Tabstop gives such tricks a name and a place. Everybody can read what a command does before they use it, and it does the same thing tomorrow."},
	DocsIntro: "Run commands from scripts with a personal key, and manage presets and house words with a workspace key.",
}
