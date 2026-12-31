package app

import (
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/imranbru99/blood-donor-finder-source-code/internal/platform"
)

// Seed fills the demo group. Every person, number and hospital is invented, and the days are relative to today.
func Seed(a *platform.App, ws, owner int64) error {
	s := &service{a: a}
	db, now := a.DB, platform.Now()
	if err := s.starter(ws, owner); err != nil {
		return err
	}
	var failed error
	add := func(table string, r Row) int64 {
		r["workspace_id"] = ws
		id, err := db.Insert(table, r)
		if err != nil && failed == nil {
			failed = fmt.Errorf("%s: %w", table, err)
		}
		return id
	}
	set := func(q string, args ...any) {
		if _, err := db.Exec(q, args...); err != nil && failed == nil {
			failed = fmt.Errorf("%s: %w", q, err)
		}
	}
	user := func(n string) int64 { return db.Int("SELECT id FROM users WHERE email=?", n+"@demo.test") }
	manager, editor, viewer := user("manager"), user("editor"), user("viewer")
	set("UPDATE org SET slug='shurjo',name_bn='সূর্য রক্তদাতা নেটওয়ার্ক',about='Students and neighbours who give blood and help families to find it. We work in Dhaka, Gazipur, Narayanganj and Chattogram.',about_bn='আমরা ছাত্রছাত্রী ও পাড়ার মানুষ। নিজেরা রক্ত দিই, আর রোগীর পরিবারকে রক্তদাতা খুঁজে পেতে সাহায্য করি। কাজ করি ঢাকা, গাজীপুর, নারায়ণগঞ্জ ও চট্টগ্রামে।',phone='01700-000100',place=106 WHERE workspace_id=?", ws)
	hos := []int64{}
	hs := []struct {
		en, bn, addr string
		place, bank  int64
	}{
		{"Nodi General Hospital", "নদী জেনারেল হাসপাতাল", "Block C, Mirpur 10", 106, 1}, {"Dhanmondi Lakeside Hospital", "ধানমন্ডি লেকসাইড হাসপাতাল", "Road 8A", 107, 1}, {"Uttara Community Clinic", "উত্তরা কমিউনিটি ক্লিনিক", "Sector 7", 108, 0},
		{"Shapla Children's Hospital", "শাপলা শিশু হাসপাতাল", "Shahbagh crossing", 118, 1}, {"Turag Medical Centre", "তুরাগ মেডিকেল সেন্টার", "Station Road", 206, 0}, {"Shitalakkhya Hospital", "শীতলক্ষ্যা হাসপাতাল", "Chashara", 301, 1}, {"Karnaphuli Medical Centre", "কর্ণফুলী মেডিকেল সেন্টার", "Panchlaish R/A", 1802, 1},
	}
	for i, h := range hs {
		hos = append(hos, add("hospitals", Row{"name": h.en, "name_bn": h.bn, "place": h.place, "address": h.addr, "phone": fmt.Sprintf("01700-0002%02d", i+1), "has_bank": h.bank, "created_at": now - 200*86400}))
	}
	mirpur := add("teams", Row{"name": "Mirpur and Uttara", "areas": "106,108,111,2", "created_at": now - 150*86400})
	south := add("teams", Row{"name": "Dhaka South", "areas": "107,110,113,114,115,117,118,3", "created_at": now - 150*86400})
	ctg := add("teams", Row{"name": "Chattogram", "areas": "18", "created_at": now - 90*86400})
	add("placed", Row{"user_id": editor, "team_id": mirpur})
	add("placed", Row{"user_id": viewer, "hospital_id": hos[0]})

	rng := rand.New(rand.NewPCG(7, 21))
	names := []string{"Tanvir Alam", "Farzana Islam", "Shafiqul Islam", "Mitu Akter", "Arif Hossain", "Nabila Rahman", "Rakib Hasan", "Sumaiya Khan", "Imtiaz Karim", "Jannat Ara", "Sabbir Ahmed", "Ruma Begum", "Habib Mia", "Lamia Sultana", "Fahim Reza", "Moushumi Das", "Zahid Khan", "Priya Saha", "Nayeem Uddin", "Shirin Akhter", "Tareq Aziz", "Afsana Mim", "Ripon Barua", "Sharmin Jahan", "Kamrul Bashar", "Oishi Roy", "Mehedi Hasan", "Tasnim Haque", "Biplob Dey", "Rehana Parvin", "Asif Iqbal", "Nusaiba Noor", "Jewel Rana", "Sanjida Haque", "Masud Parvez", "Anika Tabassum", "Shuvo Paul", "Rokeya Sultana", "Golam Rabbani", "Ishrat Zaman"}
	mix := []string{"B+", "O+", "A+", "B+", "O+", "AB+", "B+", "O+", "A+", "O+", "B+", "A+", "O-", "B+", "O+", "A-", "B+", "AB+", "O+", "B-", "A+", "O+", "B+", "O+", "AB-"}
	where := []int64{106, 106, 107, 108, 106, 111, 118, 206, 113, 112, 106, 107, 117, 201, 110, 108, 301, 116, 101, 109, 1802, 1801, 303, 1803, 1805}
	donors := []int64{}
	for i := range 92 {
		n := names[i%len(names)]
		if i >= len(names) {
			n = firstOf(names[(i*3+1)%len(names)]) + " " + lastOf(names[(i*11+5)%len(names)])
		}
		female := map[string]bool{"Farzana": true, "Mitu": true, "Nabila": true, "Sumaiya": true, "Jannat": true, "Ruma": true, "Lamia": true, "Moushumi": true, "Priya": true, "Shirin": true, "Afsana": true, "Sharmin": true, "Oishi": true, "Tasnim": true, "Rehana": true, "Nusaiba": true, "Sanjida": true, "Anika": true, "Rokeya": true, "Ishrat": true}[firstOf(n)]
		sex := "male"
		if female {
			sex = "female"
		}
		tok, last, km := platform.Token(18), "", []int64{10, 15, 25}[rng.IntN(3)]
		if rng.IntN(10) < 6 {
			last = addDays(today(), -(40 + rng.IntN(500)))
		}
		mail := ""
		if i%3 == 0 {
			mail = fmt.Sprintf("donor%02d@example.com", i+1)
		}
		by := []string{"call", "call", "whatsapp", "sms", "message"}[rng.IntN(5)]
		if mail != "" && i%6 == 0 {
			by = "email"
		}
		created := now - int64(160-i)*86400
		id := add("donors", Row{"code": fmt.Sprintf("D-%04d", i+1), "name": n, "phone": fmt.Sprintf("01700%06d", 300+i), "email": mail, "grp": mix[i%len(mix)], "sex": sex, "birth": addDays(today(), -(19*365 + rng.IntN(24*365))), "weight_ok": 1, "place": where[(i*3+i/25)%len(where)], "travel_km": km, "last_day": last, "last_comp": "whole", "reminded_for": last, "contact_by": by, "lang": []string{"bn", "bn", "en"}[i%3], "checked": i%7 != 0, "token": a.Seal(tok), "token_hash": platform.Hash(tok), "consent_at": created, "created_at": created})
		donors = append(donors, id)
	}
	set("UPDATE donors SET pause_until='always' WHERE workspace_id=? AND id IN(?,?)", ws, donors[19], donors[57])
	set("UPDATE donors SET status='unreachable' WHERE id=?", donors[63])
	set("UPDATE donors SET reach='18',place=106,travel_km=15 WHERE id=?", donors[2])
	for i, d := range []int{8, 24, 41, 66} {
		r := startReasons[i]
		add("deferrals", Row{"donor_id": donors[d], "reason": r.En, "reason_bn": r.Bn, "since": addDays(today(), -8), "until": addDays(today(), -8+int(r.Days)), "created_at": now - 7*86400})
	}

	// history: closed requests of the last months with donations
	compOf := []string{"red", "red", "whole", "platelets", "red", "plasma"}
	patients := []string{"Rahima Khatun", "Abdul Malek", "Shila Rani", "Kabir Hossain", "Mst Halima", "Nurul Amin", "Baby of Salma", "Jamal Uddin", "Hasina Banu", "Rafiq Mia"}
	request := func(r Row) int64 {
		sec := platform.Token(18)
		h := r.I("h")
		delete(r, "h")
		r["hospital_id"], r["hospital"], r["hospital_bn"], r["place"] = hos[h], hs[h].en, hs[h].bn, hs[h].place
		r["token"], r["secret"], r["secret_hash"], r["code"], r["contact_name"] = platform.Token(8), a.Seal(sec), platform.Hash(sec), "", "Kamal Hossain"
		if r["contact_phone"] == nil {
			r["contact_phone"] = fmt.Sprintf("01700%06d", 900+rng.IntN(80))
		}
		id := add("requests", r)
		set("UPDATE requests SET code=? WHERE id=?", fmt.Sprintf("R-%04d", id), id)
		return id
	}
	rules := rulesOf(s.org(ws))
	for j := range 46 {
		i := 45 - j // the oldest first
		at0 := now - int64(4+i*4)*86400 - int64(rng.IntN(36000))
		g, h, comp := mix[(i*5+2)%len(mix)], int64((i*3)%len(hs)), compOf[i%len(compOf)]
		bags := int64(1 + rng.IntN(3))
		st, end := "fulfilled", at0+int64(4+rng.IntN(20))*3600
		if i%8 == 5 {
			st, end = "expired", at0+30*3600
		} else if i%11 == 7 {
			st = "cancelled"
		}
		verified := at0 + int64(5+rng.IntN(40))*60
		first := verified + int64(4+rng.IntN(75))*60
		if st == "expired" && i%2 == 1 {
			first = 0
		}
		r := Row{"h": h, "patient": patients[i%len(patients)], "grp": g, "component": comp, "bags": bags, "reserve": 1, "needed_at": end, "urgency": urgencies[i%3], "status": st, "source": []string{"public", "hospital", "team"}[i%3], "verified_by": manager, "verified_at": verified, "verified_how": "Called the ward", "wave": 1 + rng.IntN(3), "first_accept_at": first, "created_at": at0, "closed_at": end}
		if end < now-30*86400 {
			r["patient"], r["erased"] = "", 1
		}
		id := request(r)
		if end < now-30*86400 {
			set("UPDATE requests SET contact_name='',contact_phone='' WHERE id=?", id)
		}
		used := 0
		for k := range donors {
			d := donors[(k*7+i*13)%len(donors)]
			row, _ := db.One("SELECT * FROM donors WHERE id=?", d)
			if row.S("grp") != g || used >= int(bags)*3+2 {
				continue
			}
			if st == "fulfilled" && used < int(bags) && row.S("last_day") != "" && rules.nextAfter(row.S("last_day"), row.S("last_comp"), row.S("sex")) > dayOf(end) {
				continue // still waiting on that day
			}
			as := "declined"
			switch {
			case st == "fulfilled" && used < int(bags):
				as = "gave"
			case used%3 == 1 || st != "fulfilled":
				as = "released"
			case used == int(bags)+3:
				as = "noshow"
			}
			ask := add("asks", Row{"request_id": id, "donor_id": d, "wave": 1 + used/4, "km": int64(distance(row.I("place"), hs[h].place) + .5), "status": as, "token": platform.Token(12), "asked_at": verified, "answered_at": verified + int64(used+1)*600, "via": "link"})
			if as == "gave" {
				day := dayOf(end)
				add("donations", Row{"donor_id": d, "request_id": id, "ask_id": ask, "day": day, "component": comp, "grp": g, "place": hs[h].place, "at_name": hs[h].en, "confirmed_by": viewer, "confirmed_role": "viewer", "card": platform.Token(10), "created_at": end})
				if day > row.S("last_day") {
					set("UPDATE donors SET last_day=?,last_comp=?,reminded_for=?,checked=1 WHERE id=?", day, comp, day, d)
				}
			}
			used++
		}
	}

	// rare groups travel further, and some of them are free today
	set("UPDATE donors SET last_day='',reminded_for='',travel_km=25,place=CASE WHEN place/100 IN(1,2,3) THEN place ELSE 106 END WHERE workspace_id=? AND grp IN('O-','AB+','A-') AND status='active' AND id NOT IN(SELECT donor_id FROM donations)", ws)

	// the live board
	soon := func(h int64) int64 { return (now/1800+1)*1800 + h*3600 }
	type live struct {
		h           int64
		grp, comp   string
		bags, hours int64
		urg, note   string
		allow       int
		yes, waves  int
		ago         int64
	}
	for i, l := range []live{
		{0, "B+", "red", 3, 8, "urgent", "Come to gate 2 and ask for the blood bank on the ground floor.", 1, 2, 1, 5400},
		{3, "O-", "red", 1, 4, "critical", "Third floor, room 305.", 0, 0, 1, 1500},
		{0, "O+", "platelets", 2, 20, "urgent", "", 1, 1, 1, 3000},
		{1, "A+", "whole", 2, 47, "normal", "Planned operation on the heart.", 0, 1, 1, 40000},
		{2, "AB+", "plasma", 1, 26, "normal", "", 1, 0, 1, 9000},
		{6, "B+", "red", 2, 12, "urgent", "", 0, 1, 1, 6000},
		{4, "O+", "red", 1, 9, "urgent", "", 0, 0, 1, 2400},
	} {
		id := request(Row{"h": l.h, "patient": patients[(i*3+1)%len(patients)], "ward": fmt.Sprintf("Ward %d, bed %d", 3+i, 11+i), "grp": l.grp, "component": l.comp, "bags": l.bags, "reserve": 1, "allow": l.allow, "needed_at": soon(l.hours), "urgency": l.urg, "note": l.note, "status": "open", "source": []string{"hospital", "public", "team"}[i%3], "verified_by": manager, "verified_at": now - l.ago, "verified_how": "Called the ward and saw the slip", "wave_at": now, "created_at": now - l.ago - 900})
		for w := range l.waves {
			if _, err := s.wave(id, int64(w), false); err != nil && failed == nil {
				failed = err
			}
		}
		ks, _ := db.All("SELECT id FROM asks WHERE request_id=? ORDER BY id", id)
		set("UPDATE asks SET asked_at=? WHERE request_id=?", now-l.ago+60, id)
		set("UPDATE messages SET created_at=? WHERE request_id=?", now-l.ago+60, id)
		for k, ask := range ks {
			switch {
			case k < l.yes:
				if err := s.answer(ask.I("id"), "accept", 0, "", "link"); err != nil && failed == nil {
					failed = err
				}
			case k == l.yes+1:
				if err := s.answer(ask.I("id"), "no", 0, "Travelling today", "link"); err != nil && failed == nil {
					failed = err
				}
			}
			set("UPDATE asks SET answered_at=? WHERE id=? AND answered_at>0", now-l.ago+int64(8+k*6)*60, ask.I("id"))
		}
		set("UPDATE requests SET first_accept_at=? WHERE id=? AND first_accept_at>0", now-l.ago+8*60, id)
		set("UPDATE requests SET wave_at=? WHERE id=?", now+int64(14+i*5)*60, id)
	}
	// one bag has already arrived at the first request
	k, _ := db.One("SELECT a.id FROM asks a JOIN requests r ON r.id=a.request_id WHERE r.workspace_id=? AND a.status='accepted' AND r.grp='B+' AND r.bags=3", ws)
	if k != nil {
		if err := s.donate(k.I("id"), today(), viewer, "viewer"); err != nil && failed == nil {
			failed = err
		}
	}
	request(Row{"h": 1, "patient": "Selina Parvin", "ward": "ICU 2", "grp": "A-", "component": "red", "bags": 2, "reserve": 1, "allow": 1, "needed_at": soon(10), "urgency": "critical", "status": "new", "source": "public", "created_at": now - 700, "note": "The doctor says it is needed tonight."})
	request(Row{"h": 0, "patient": "Monir Khan", "ward": "Ward 5", "grp": "O+", "component": "red", "bags": 1, "reserve": 1, "needed_at": soon(30), "urgency": "normal", "status": "new", "source": "hospital", "created_by": viewer, "created_at": now - 4200})

	// calls and opened numbers
	ks, _ := db.All("SELECT a.*,r.code FROM asks a JOIN requests r ON r.id=a.request_id JOIN donors d ON d.id=a.donor_id WHERE a.workspace_id=? AND r.status='open' AND a.status='asked' AND d.contact_by<>'message' ORDER BY a.id LIMIT 6", ws)
	for i, k := range ks {
		at := now - int64(i+1)*1300
		add("calls", Row{"ask_id": k["id"], "request_id": k["request_id"], "donor_id": k["donor_id"], "user_id": editor, "result": []string{"no_answer", "busy", "no_answer"}[i%3], "created_at": at})
		add("reveals", Row{"ask_id": k["id"], "request_id": k["request_id"], "donor_id": k["donor_id"], "user_id": editor, "who": "Sadia Karim", "reason": k["code"], "ip": "192.0.2.14", "created_at": at - 60})
	}
	yes, _ := db.One("SELECT a.*,r.code FROM asks a JOIN requests r ON r.id=a.request_id WHERE a.workspace_id=? AND a.status='accepted' LIMIT 1", ws)
	if yes != nil {
		add("reveals", Row{"ask_id": yes["id"], "request_id": yes["request_id"], "donor_id": yes["donor_id"], "who": "family", "reason": yes["code"], "ip": "192.0.2.80", "created_at": now - 600})
	}

	// stock, camps, shifts and protection
	for h, id := range hos {
		if hs[h].bank == 0 {
			continue
		}
		for _, c := range stocked {
			for i, g := range groups {
				low := []int64{6, 2, 5, 2, 6, 2, 3, 1}[i]
				n := low + int64(rng.IntN(9)) - 2
				if c != "red" {
					low, n = low/2, max(0, n/2)
				}
				if h == 0 && c == "red" && (g == "O-" || g == "B+") {
					n = 1
				}
				add("stock", Row{"hospital_id": id, "component": c, "grp": g, "units": max(0, n), "low": low, "updated_at": now - 5400, "updated_by": viewer})
			}
		}
	}
	for i, g := range []string{"A+", "O+", "O-", "B+"} {
		left := db.Int("SELECT units FROM stock WHERE hospital_id=? AND component='red' AND grp=?", hos[0], g)
		add("stock_log", Row{"hospital_id": hos[0], "component": "red", "grp": g, "was": left + 2 + int64(i%2), "units": left, "user_id": viewer, "created_at": now - int64(5400+(3-i)*7000)})
	}
	add("appeals", Row{"hospital_id": hos[0], "component": "red", "grps": "O-,B+", "until": addDays(today(), 6), "created_by": viewer, "created_at": now - 5000})
	camp := func(name, bn, venue string, place int64, day string) int64 {
		return add("camps", Row{"name": name, "name_bn": bn, "venue": venue, "place": place, "day": day, "start": 540, "stop": 840, "slot_min": 30, "per_slot": 4, "token": platform.Token(8), "created_at": now - 20*86400, "note": "Please eat breakfast before you come."})
	}
	c1, c2 := camp("Campus blood camp", "ক্যাম্পাস রক্তদান শিবির", "College hall, Mirpur 2", 106, today()), camp("Victory month camp", "বিজয়ের মাসের রক্তদান শিবির", "Community centre", 1802, addDays(today(), 16))
	for i := range 31 {
		st, cid := "registered", c1
		switch {
		case i < 8:
			st = "gave"
		case i < 10:
			st = "deferred"
		case i < 14:
			st = "arrived"
		case i > 22:
			cid = c2
		}
		add("camp_regs", Row{"camp_id": cid, "name": names[(i*3)%len(names)], "phone": fmt.Sprintf("01700%06d", 700+i), "grp": []string{"", mix[i%len(mix)]}[min(1, i%5)], "slot": 540 + 30*(i/3%10), "status": st, "token": platform.Token(12), "created_at": now - int64(9-i%9)*86400, "arrived_at": map[bool]int64{true: now - 3600, false: 0}[i < 14]})
	}
	sat, _ := time.Parse(dayForm, today())
	sat = sat.AddDate(0, 0, -(int(sat.Weekday())+1)%7)
	who := []int64{editor, manager, 0, owner}
	for d := range 14 {
		for t, team := range []int64{mirpur, south, ctg} {
			if (d+t)%3 == 2 {
				continue
			}
			add("shifts", Row{"team_id": team, "user_id": who[(d+t*2)%4], "day": sat.AddDate(0, 0, d).Format(dayForm), "start": []int64{480, 840}[(d+t)%2], "stop": []int64{840, 1320}[(d+t)%2], "created_at": now - 86400})
		}
	}
	first := db.Int("SELECT MAX(id) FROM requests WHERE workspace_id=? AND status='open'", ws)
	add("abuse", Row{"request_id": first, "kind": "money", "body": "A man called me after I accepted and asked for 500 taka for the ambulance.", "contact": "donor07@example.com", "created_at": now - 2600})
	add("abuse", Row{"kind": "privacy", "body": "Somebody posted my number in a group chat.", "status": "handled", "result": "Called both people, the post was deleted.", "handled_by": manager, "created_at": now - 12*86400})
	add("blocks", Row{"hash": s.phoneHash("01700000666"), "hint": "•••666", "reason": "Asked three families for money", "created_by": manager, "created_at": now - 30*86400})
	return failed
}

func firstOf(n string) string {
	for i, r := range n {
		if r == ' ' {
			return n[:i]
		}
	}
	return n
}

func lastOf(n string) string { return n[len(firstOf(n))+1:] }
