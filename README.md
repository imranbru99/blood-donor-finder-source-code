<p align="center"><img src="web/static/icon.svg" width="84" alt="Pashe icon, a blood bag that sends a signal"></p>

<h1 align="center">Pashe: blood donor finder source code for Bangladesh</h1>

<p align="center">A self-hosted blood donation app in Go that asks a few suitable donors nearby, in waves, and keeps every phone number private until the donor says yes. Bangla and English.</p>

![A blood request with the donors who accepted, the current wave and the queue](docs/screenshots/request.jpg)

> **Not an emergency service and no medical advice.** In an emergency go to the nearest hospital or call 999. The rules in this software only help to choose whom to ask. The blood bank decides who may give and what a patient receives. Blood is given freely. It is never sold here.

## What it does

A family or a ward asks for blood. A volunteer checks the request. Pashe then finds donors with the right group who live close enough and can give on that day, and asks a few of them at a time. When enough have accepted it stops, and everybody else is left in peace.

- **For voluntary donor groups:** a live board, teams with their own areas, a call list with a script, shifts, blood camps and reports.
- **For hospitals:** their own requests, confirmed donations, a stock table and low stock appeals.
- **For families:** a request form without an account and a private page that shows each step.
- **For donors:** a private page without an account, with pause, waiting periods, export, erase, and a list of everybody who opened the number.

## Screenshots

| | |
|---|---|
| ![Home page with open blood requests as bag labels](docs/screenshots/home.jpg) Home page | ![Board with requests to check, open requests and waves](docs/screenshots/dashboard.jpg) Live board |
| ![Call list where each phone number is hidden behind a button](docs/screenshots/call-list.jpg) Call list | ![Donor list by blood group without phone numbers](docs/screenshots/donors.jpg) Donors, without numbers |
| ![Blood stock table of a hospital with low groups marked](docs/screenshots/blood-stock.jpg) Blood stock of a hospital | ![Blood camp with time slots and check-in](docs/screenshots/blood-camp.jpg) Blood camp and check-in |
| ![Report with time to the first acceptance and fulfilled share](docs/screenshots/reports.jpg) Reports | ![Abuse reports, block list and the log of opened numbers](docs/screenshots/protection.jpg) Protection |
| ![Private donor page with next date, badges and waiting periods](docs/screenshots/donor-page.jpg) Private page of a donor | ![Public page of a donor group in Bangla](docs/screenshots/public-group-bangla.jpg) Public page in Bangla |

<p align="center"><img src="docs/screenshots/donor-answer-bangla-mobile.jpg" width="300" alt="Request to a donor in Bangla on a phone, with a large yes button"><br>What a donor sees on a phone</p>

## How a request travels

1. **Ask.** A family fills in the public form, a hospital login or a volunteer does it, or another system sends it through the API. A photo or PDF of the slip can be added.
2. **Check.** Nothing is public yet and no donor is asked. A volunteer calls the ward and writes down how the request was checked.
3. **Rank.** The same blood group comes first. When the hospital allows it, compatible groups for red cells, plasma or platelets follow. Then distance, days since the last request, and earlier answers count. Donors in a waiting period, on pause, too far away or already on the way for somebody else are left out. The queue shows the reason for each place.
4. **Wave.** The first wave asks a few donors for each open bag. The next one starts by itself after 10, 30 or 180 minutes, depending on urgency, and waits at night unless the matter is urgent within hours. All numbers can be changed.
5. **Answer.** The donor opens a private link and chooses yes, not this time, or ask me later. Never more donors than bags plus reserve can accept, even when many press at the same second.
6. **Meet.** Only now the donor sees the contact and the family can open the number of this donor, for this request.
7. **Confirm.** The hospital or a volunteer records the donation. The next possible date moves, the donor gets a thank-you card without any detail about the patient, and the last bag closes the request.

### Who sees a phone number

| Who | What | When |
|---|---|---|
| Everybody | Nothing about donors | Always |
| Volunteer | One number at a time, by pressing a button | For an open request in the area of the team, unless the donor wants messages only |
| Family and hospital | The number of a donor who accepted | After the yes, for this request |
| Coordinator | A number, with a written reason | The donor can read the reason |
| Donor | Everything stored, and who opened the number | Always |

Lists, exports and the API never contain a phone number. Each opening is stored with name, time and reason.

## Modules

| Module | What is inside |
|---|---|
| Board | Requests to check, open requests, waves, answers, shifts and low stock, updated live |
| Requests | Form, document, check, waves, queue with reasons, messages, share text, extend and close |
| Call list | Most urgent first, script in the language of the donor, results, call back. A number opened by one person is reserved for 15 minutes |
| Donors | Sign-up with consent text, areas, waiting periods, pause, next date, badges, export and erase |
| Rules | Age, weight, days between donations by sex and component, reasons for waiting, waves, quiet hours |
| Hospitals and stock | Bags typed in by hand, limits, change log, low stock appeal on the public page |
| Blood camps | Time slots with places, registration, pass, check-in, turned away or gave blood |
| Teams and shifts | Areas by district or upazila, weekly roster, open shifts |
| Messages | Email, text to copy, or your own SMS gateway through a webhook, with a log and retries |
| Protection | Abuse reports, block list with scrambled numbers, access log, rate limits, automatic erasure |
| Reports | Median time to the first yes, fulfilled share, by district and blood group, CSV without personal data |

## Roles

| Role | Can do |
|---|---|
| Owner | Everything, including the plan, payments and the SMS gateway |
| Coordinator | All areas, teams, rules, camps, abuse reports, block list and access log |
| Volunteer | Requests, donors, calls and messages in the area of the team |
| Hospital | Its own requests and its own stock. Sees a donor only after the donor accepted |

The rights are checked on the server for each page, form, file and API call. Platform administrators and support staff have a separate area.

## Public pages and business features

- Home, features, prices, questions, blog, contact, terms, privacy, status and API documentation
- Open requests with filters, a page for each donor group, a compatibility table, abuse report
- Several groups on one installation, each with its own data
- Plans in taka for the group software only: free, ৳900 and ৳2,900 per month. Manual payment with a reference, or Stripe Checkout when keys are set
- Invitations, API keys, activity log, support tickets, notifications
- Every person chooses Bangla or English. Donors get messages in their own language

## Real-time features

The board, request page, call list, stock and camp desk update through server-sent events as soon as somebody answers, calls or checks in. The countdown shows when the next wave starts. The public request page and the page of the family refresh by themselves about every 20 seconds.

## API

Coordinators create keys under **API keys**, read only or read and write. The API returns initials instead of patient names, and no phone numbers.

```bash
curl -H "Authorization: Bearer YOUR_KEY" "http://127.0.0.1:8080/api/v1/requests?status=open"
```

There are endpoints for requests, donors (codes only), stock, reports, places and hospitals. The full list is on `/docs` of your installation.

## Quick start

You need Go 1.27 or newer. There is nothing else to install: the database is a file.

```bash
git clone https://github.com/imranbru99/blood-donor-finder-source-code.git
cd blood-donor-finder-source-code
go run . -demo
```

Open http://127.0.0.1:8080. The password of every demo account is `demo-pass-2026`.

| Login | Role |
|---|---|
| owner@demo.test | Owner |
| manager@demo.test | Coordinator |
| editor@demo.test | Volunteer |
| viewer@demo.test | Hospital |
| admin@demo.test, support@demo.test | Platform administrator, support |

All people, hospitals and phone numbers in the demo are invented.

## Production

```bash
cp .env.example .env   # set BASE_URL, ADMIN_EMAIL, ADMIN_PASSWORD and the mail server
docker compose up -d --build
```

- Put a reverse proxy with HTTPS in front, for example Caddy or nginx, and set `TRUST_PROXY=true`. Turn off buffering for the live updates.
- Back up the data folder. It holds the database and the key that protects private links and stored secrets.
- Have the terms, the privacy policy and the eligibility rules reviewed by people who know your country and your blood bank.
- The SMS gateway is set per group under **Rules and settings**: address, JSON or form, field names and key. Each request carries an HMAC signature in `X-Signature`.

## Technology

Go standard library for HTTP and templates, SQLite through a driver without C, plain CSS and a little JavaScript. No framework, no build step, one binary.

```text
main.go              start, flags, shutdown
internal/platform/   accounts, workspaces, billing, languages, live updates, admin
internal/app/        donors, requests, waves, camps, stock, reports, API
  rules.go           compatibility, eligibility, ranking, wave size
  geo.go             64 districts and their upazilas with coordinates
  dict.go            Bangla text for every English phrase
web/templates/       pages
web/static/          styles, scripts, icon
```

## Tests

```bash
go test ./...
```

The tests cover the compatibility table, eligibility by age, sex and component, ranking, waves, many donors accepting at the same time, camp places, the way from request to thank-you card, export and erase, roles, areas and separate groups in pages, files and API, and that no donor number appears where it should not. Every page is opened in both languages and in each state a record can have. One test fails when a phrase has no Bangla text.

## Known limits

- Distances are straight lines between approximate centres of upazilas and city thanas, not roads.
- The eligibility rules are common starting values. They are not a national guideline and not medical advice.
- A phone number is not verified by a code. A volunteer confirms it with the first call.
- Without an SMS gateway or a mail server, volunteers send the prepared texts by hand.
- Administration pages, API documentation and blog posts are in English. Names, notes and other text that people type in are not translated.
- Not tested here: Docker, real Stripe payments, a live mail server and a real SMS provider.
- One server with one database file. There is no cluster mode.

## License

[MIT](LICENSE)

## 🤝 Let's Connect & Collaborate

I am open to **Senior Remote Full-Stack Roles**, **AI Platform Architecture Contracts**, and **Enterprise Technical Advisory**.

- **Timezone:** UTC+6 (Dhaka / Rangpur, Bangladesh) — Flexible overlap with US, UK, and European business hours.
- **Delivery Mode:** Async-ready, Slack, Discord, Jira, GitHub, and production-first accountability.

| Channel | Address / Handle | Quick Action |
| --- | --- | --- |
| 🌐 **Primary Portfolio** | [imrandev.bd](https://imrandev.bd) | [Visit Site ↗](https://imrandev.bd) |
| 📝 **Contact Page** | [imrandev.bd/contact](https://imrandev.bd/contact) | [Start a Project ↗](https://imrandev.bd/contact) |
| 📦 **Packagist Packages** | [packagist.org/packages/imrandevbd/](https://packagist.org/packages/imrandevbd/) | [View Packages ↗](https://packagist.org/packages/imrandevbd/) |
| 💼 **LinkedIn Profile** | [linkedin.com/in/imranbru99](https://www.linkedin.com/in/imranbru99) | [Connect ↗](https://www.linkedin.com/in/imranbru99) |
| 🐙 **GitHub Profile** | [github.com/imranbru99](https://github.com/imranbru99) | [Follow ↗](https://github.com/imranbru99) |
| 💬 **WhatsApp Direct** | +880 1576-918420 | [Chat Now ↗](https://wa.me/8801576918420) |
| 📧 **Direct Email** | me@imrandev.bd | [Send Email ↗](mailto:me@imrandev.bd) |
| 🐦 **X (Twitter)** | [@imrandev_bd](https://x.com/imrandev_bd) | [Follow ↗](https://x.com/imrandev_bd) |
| 📺 **YouTube Tech** | [@ImranDevBD](https://www.youtube.com/@ImranDevBD) | [Subscribe ↗](https://www.youtube.com/@ImranDevBD) |
