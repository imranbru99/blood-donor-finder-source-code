// Package app contains the product modules.
package app

import "github.com/imranbru99/blood-donor-finder-source-code/internal/platform"

// Brand is the product description used on every page.
var Brand = platform.Brand{
	Name: "Pashe", Tagline: "A blood donor nearby, asked with care",
	Description: "Pashe is a self-hosted blood donor finder for Bangladesh. Voluntary groups, hospitals and families find an eligible donor nearby, and a phone number stays private until the donor agrees.",
	Repo:        "https://github.com/imranbru99/blood-donor-finder-source-code",
	Features: []platform.Feature{
		{Icon: "search", Title: "Finds the right donor first", Text: "The same blood group comes first, then distance, days since the last request and how somebody answered before. Every place in the queue is explained."},
		{Icon: "layers", Title: "Asks in waves", Text: "A few donors are asked at a time. The next wave starts by itself when nobody answers, and stops when enough have accepted."},
		{Icon: "shield", Title: "Numbers stay private", Text: "No list, export or API contains a phone number. Each time a number is opened, the donor can read who did it and why."},
		{Icon: "check", Title: "Rules the group decides", Text: "Age, weight, days between donations and waiting periods, for example after a tattoo or an illness. The blood bank always has the last word."},
		{Icon: "chat", Title: "Call list with a script", Text: "Volunteers see whom to call next, what to say and what others have tried. Two people never call the same donor at once."},
		{Icon: "clock", Title: "Blood camps", Text: "People register for a time, get a pass and are checked in at the desk. No crowd at ten in the morning."},
		{Icon: "chart", Title: "Stock and low stock appeals", Text: "Blood banks type in their bags. When a group runs low, one click puts an appeal on the public page."},
		{Icon: "globe", Title: "Bangla and English", Text: "Every person chooses a language. Donors get their messages in the language they picked."},
	},
	FAQ: []platform.QA{
		{Q: "Is this an emergency service?", A: "No. Nobody can promise that a donor will come. In an emergency go to the nearest hospital or call 999, and ask its blood bank at the same time."},
		{Q: "Does blood cost anything here?", A: "No. Blood is given freely and is never sold. Whoever asks for money is reported and blocked. A hospital may charge its own fee for testing the blood."},
		{Q: "Who sees the phone number of a donor?", A: "A trained volunteer of the group may open it to call about one request, unless the donor wants messages only. The family sees it after the donor has accepted, and only for that request. Every opening is recorded and the donor can read the record."},
		{Q: "Who decides whether I may give blood?", A: "The doctor and the blood bank on site. The rules in this software only help to avoid asking people who are probably not able to give at the moment."},
		{Q: "Can I delete my data?", A: "Yes. On your donor page you can download everything as a file and erase it at once. No account and no email are needed for that."},
		{Q: "Does it send SMS?", A: "Yes, when the group connects its own SMS gateway. Without one, donors with an email address get an email, and for everybody else the volunteer copies the ready text into a messenger."},
	},
	Plans: []platform.Plan{
		{Key: "free", Name: "Neighbourhood", Blurb: "For a student club or a small group.", Limits: map[string]int64{"donors": 200, "seats": 5}, Perks: []string{"200 donors", "5 logins", "Unlimited requests", "All functions"}},
		{Key: "district", Name: "District", Blurb: "For a group with several teams.", Price: 90000, Limits: map[string]int64{"donors": 3000, "seats": 30}, Perks: []string{"3,000 donors", "30 logins", "Unlimited requests", "All functions"}},
		{Key: "country", Name: "Country", Blurb: "For networks and hospital chains.", Price: 290000, Limits: map[string]int64{"donors": -1, "seats": -1}, Perks: []string{"Unlimited donors", "Unlimited logins", "Unlimited requests", "All functions"}},
	},
	Nav: []platform.NavItem{
		{Href: "/app/requests", Label: "Requests", Icon: "file", Min: "viewer"}, {Href: "/app/calls", Label: "Call list", Icon: "chat", Min: "editor"}, {Href: "/app/donors", Label: "Donors", Icon: "users", Min: "editor"}, {Href: "/app/stock", Label: "Blood stock", Icon: "chart", Min: "viewer"}, {Href: "/app/camps", Label: "Blood camps", Icon: "clock", Min: "editor"}, {Href: "/app/messages", Label: "Messages", Icon: "mail", Min: "editor"}, {Href: "/app/roster", Label: "Shifts", Icon: "list", Min: "editor"}, {Href: "/app/reports", Label: "Reports", Icon: "layers", Min: "viewer"}, {Href: "/app/hospitals", Label: "Hospitals", Icon: "home", Min: "viewer"}, {Href: "/app/teams", Label: "Teams and areas", Icon: "globe", Min: "manager"}, {Href: "/app/safety", Label: "Protection", Icon: "shield", Min: "manager"}, {Href: "/app/rules", Label: "Rules and settings", Icon: "check", Min: "manager"},
	},
	Currency: "৳", CurrencyCode: "BDT",
	Roles: map[string]string{"owner": "Owner", "manager": "Coordinator", "editor": "Volunteer", "viewer": "Hospital"},
	RoleInfo: []platform.QA{
		{Q: "Owner", A: "Everything, including the plan, payments and the SMS gateway."},
		{Q: "Coordinator", A: "All areas, teams, rules, camps, reports about abuse, the block list and the log of opened numbers."},
		{Q: "Volunteer", A: "Requests, donors, calls and messages in the area of their team. Opens a number only for an open request."},
		{Q: "Hospital", A: "Its own requests and its own blood stock. Sees a donor only after the donor has accepted."},
	},
	Post: platform.Post{Title: "Ask eight, not eighty", Summary: "Why a blood request should travel in waves.",
		Body: "A patient needs two bags of B positive by the evening. Somebody posts it everywhere, and within an hour the family has sixty calls. Forty of them come from the wrong side of the city, and ten people arrive although two would have been enough. Next month, fewer of them answer.\n\nIt works better in small steps. Ask eight people who live nearby, whose last donation is long enough ago and who have not been asked this week. Wait half an hour. If two say yes, stop. If not, ask the next eight.\n\nPashe does this by itself and keeps one donor in reserve, because somebody may be stuck in traffic. The donors who were not asked today are rested and willing tomorrow."},
	About:     []string{"Pashe means at your side in Bangla. In Bangladesh much of the blood for patients comes from people whom a friend of a friend has called.", "Voluntary groups do this work with spreadsheets, social media posts and their private phones. Pashe gives them a tool that finds the nearest donor who can give, and that treats a donor's number and time with respect."},
	DocsIntro: "Create requests, read their progress, update blood stock and load reports from your own software. The API never returns the name or number of a donor, a patient or a family.",
	Privacy: []platform.QA{
		{Q: "What a donor gives us", A: "Name, mobile number, blood group, date of birth, sex, place, last donation and waiting periods, and an email address if wanted. They are used only to ask for blood donations. A donor can export or erase everything on the donor page."},
		{Q: "What a family gives us", A: "Name of the patient, hospital, a contact person and a document if wanted. Public pages show initials only. Names, numbers and documents are erased 30 days after a request is closed, unless the group sets another time."},
		{Q: "Who sees a phone number", A: "Volunteers for one open request, unless the donor wants messages only, and the family after the donor has accepted. Each opening is stored for one year with name, time and reason."},
	},
}
