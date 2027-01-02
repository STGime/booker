// Legal pages: legal notice (Impressum), privacy policy, terms. Operator:
// Eurobase OÜ, with the company details of eurobase.app (legalStrings.ts in
// the Eurobase site). Unlike the marketing copy, these name every service
// we use: the GDPR requires it. Keep the privacy policy in step with what
// the product really collects and which providers get what.
import brand from '../../../../packages/brand/brand.json';

const B = brand.name;

export const COMPANY = {
  name: 'Eurobase OÜ',
  street: 'Ahtri 12',
  city: '15551 Tallinn',
  registry: '17557586',
  // The company's official address (Estonian company registry). Every
  // other address is on the product's own domain.
  email: 'contact@eurobase.app',
  dpo: `dpo@${brand.domain}`,
  abuse: `abuse@${brand.domain}`,
  security: `security@${brand.domain}`,
  support: brand.supportEmail,
};
const c = COMPANY;

/** The data processing agreement's version (the API's booking.DPAVersion: keep in step). */
export const DPA_VERSION = '2026-12-10';

/** A section: optional heading, paragraphs (strings) and lists ({ list }). */
const en = {
  'legal-notice': {
    h1: 'Legal notice',
    updated: 'Last updated: 8 December 2026',
    sections: [
      {
        blocks: [
          `${B} is a service of`,
          {
            list: [
              `${c.name}, private limited company (osaühing)`,
              `${c.street}, ${c.city}, Estonia`,
              `Registry code ${c.registry} (Estonian commercial register, äriregister)`,
              'Not VAT-registered (below the Estonian €40,000 threshold)',
              'Share capital: €1',
              'Local contact person: E-Residency Hub OÜ (Estonian Commercial Code §631)',
            ],
          },
        ],
      },
      {
        h: 'Contact',
        blocks: [
          {
            list: [
              `Questions about ${B}: ${c.support}`,
              `General and formal notices: ${c.email}`,
              `Data protection: ${c.dpo}`,
              `Security issues: ${c.security}`,
              `Abuse reports and EU Digital Services Act contact point: ${c.abuse}`,
            ],
          },
        ],
      },
      {
        h: 'Responsible for the content',
        blocks: [`${c.name}, at the address above, acting through its board members as listed in the Estonian commercial register.`],
      },
      {
        h: 'Information under Estonian law',
        blocks: [
          'Published under the Estonian Information Society Services Act (Infoühiskonna teenuse seadus) §4 and the E-Commerce Directive (2000/31/EC). We are not obliged and not willing to take part in dispute resolution before a consumer arbitration board.',
        ],
      },
    ],
  },
  privacy: {
    h1: 'Privacy policy',
    updated: 'Last updated: 2 January 2027',
    sections: [
      {
        h: '1. Who is responsible',
        blocks: [
          `${B} is run by ${c.name}, ${c.street}, ${c.city}, Estonia, registry code ${c.registry} ("we"). We are the controller for the data described in sections 2 to 4. For questions about your data, write to ${c.dpo}.`,
        ],
      },
      {
        h: '2. Visiting this website',
        blocks: [
          'When you open a page, our servers receive your IP address, your browser type, the page you asked for and the time. We use this to deliver the page and to protect the service against misuse (Art. 6(1)(f) GDPR, legitimate interest). Server logs are kept for at most 30 days.',
          'This website sets no cookies and uses no analytics, advertising or social media trackers. Fonts and scripts come from our own servers. The live demo of the booking widget runs on test data: what you type in there is deleted within about an hour; copies in our backups are deleted when those backups expire. Before a question to the free-text search, your browser solves a small computing task from our server (a robot check); no third party is involved and nothing about you is stored for it.',
          'If you log in, your browser keeps your sign-in in its local storage until you log out. That is needed for the login to work (Art. 6(1)(b) GDPR).',
          'The home page shows a video hosted on YouTube (Google Ireland Limited, Gordon House, Barrow Street, Dublin 4, Ireland). Until you click play, nothing is loaded from YouTube. When you click play, your browser loads the video from youtube-nocookie.com; Google then receives at least your IP address and which video you watch, may store information on your device and may process data in the USA. The legal basis is your consent, given by clicking play (Art. 6(1)(a) GDPR); you give it again each time. See Google’s privacy policy at https://policies.google.com/privacy.',
        ],
      },
      {
        h: '3. The waiting list',
        blocks: [
          'When you join the waiting list we store your email address, your language, the kind of venue if you tell us, the page you signed up on, the version of the text you agreed to, and when you signed up and confirmed.',
          `We use this to confirm your address, to invite you to ${B}, and to write to you now and then about what is new (Art. 6(1)(a) GDPR, consent). You can withdraw your consent and leave the list at any time by replying to one of our emails or writing to ${c.dpo}; this does not affect what we did before.`,
          'Your address only counts once you have clicked the confirmation link we email you. Addresses not confirmed within 7 days are deleted automatically. Confirmed entries are kept until you leave the list, at most 24 months after you joined. Confirmation links are stored only in scrambled (hashed) form.',
          'To stop misuse of the form we count sign-ups per IP address for a short time, in memory only.',
        ],
      },
      {
        h: '3a. Trying the app',
        blocks: [
          'Once you have confirmed your address we email you a sign-in for the demo: your address and a simple password. We store the password only in scrambled (hashed) form, with the waiting-list entry, and delete it with it.',
          'Each time you sign in you get your own copy of a demo venue with made-up bookings. Everything you change there is deleted when you sign out, at the latest 8 hours after you signed in. Your browser keeps the demo sign-in only in this tab (session storage).',
          `If you send us a question with “Ask us!” (in the app or on this website), we store it with your email address, the page or part of the app you were on and your language, to answer you (Art. 6(1)(b) GDPR). Questions are deleted after one year, or earlier if you ask us at ${c.dpo}.`,
          'To stop people guessing passwords we count sign-in attempts per address and per IP address for a short time, in memory only.',
        ],
      },
      {
        h: '4. Your account',
        blocks: [
          `If you have an account, we process your email address, your sign-in data and the venues you belong to, so that ${B} works for you (Art. 6(1)(b) GDPR). We keep them until you delete your account.`,
        ],
      },
      {
        h: '5. Your guests’ data (processing for venues)',
        blocks: [
          `Venues use ${B} to take bookings from their guests: names, email addresses, phone numbers, notes and the bookings themselves. For this data the venue is the controller and we process it on its behalf, under a data processing agreement (Art. 28 GDPR). Guests should address requests about their data to the venue; we help the venue to answer them (export and erasure are built in).`,
          'We do not use guest data or bookings to train AI models.',
        ],
      },
      {
        h: '6. Services we use',
        blocks: [
          'Each provider gets only what it needs for its job:',
          {
            list: [
              'Eurobase, our own platform, hosted by Scaleway SAS (France): stores all data, files and backups, and handles sign-in.',
              'Scaleway SAS (France): runs our servers.',
              'Features & Labels, Inc. (fal.ai, USA), and where switched on Scaleway SAS (France): run the Mistral AI model behind the free-text search in the booking widget. They receive the text a guest types, with email addresses and phone numbers removed, and the venue’s offers and free times.',
              'Resend, Inc. (USA): sends emails, such as the waiting-list confirmation and booking emails. It receives the recipient’s address and the email’s content. We are moving to an EU email provider before the public launch.',
              'Mollie B.V. (Netherlands), once payments are live: processes deposits directly for the venue.',
            ],
          },
          'We may also share data with professional advisers under confidentiality, and with authorities where the law requires it.',
        ],
      },
      {
        h: '7. Transfers outside the EU',
        blocks: [
          'All data is stored in the EU (France). Two providers are outside the EU, both in the USA: Resend, for sending emails, and fal.ai, for the free-text search. Transfers rely on the EU standard contractual clauses and, where the provider is certified, the EU-US Data Privacy Framework. If you play the video on the home page, Google may also process data in the USA (see section 2).',
        ],
      },
      {
        h: '8. Your rights',
        blocks: [
          `Under the GDPR you can ask us for a copy of your data, have it corrected or deleted, restrict or object to its use, get it in a machine-readable format, and withdraw consent at any time. Write to ${c.dpo}. We answer within one month and do not charge for it.`,
          'You can also complain to a data protection authority. Ours is the Estonian Data Protection Inspectorate (Andmekaitse Inspektsioon), Tatari 39, 10134 Tallinn, www.aki.ee. You may also turn to the authority in the EU country where you live or work.',
          'We do not make automated decisions about you that have legal or similarly significant effects.',
        ],
      },
      {
        h: '9. Security',
        blocks: [
          'All traffic is encrypted (TLS). Each venue’s data is separated, access is limited by role, API keys and confirmation links are stored only as hashes, and venues are backed up every night. If a data breach is likely to put you at high risk, we tell you without undue delay.',
        ],
      },
      {
        h: '10. Changes',
        blocks: ['If we change this policy in an important way, we post the new version here and tell account holders by email before it takes effect.'],
      },
    ],
  },
  terms: {
    h1: 'Terms of use',
    updated: 'Last updated: 8 December 2026',
    sections: [
      {
        h: '1. Who we are',
        blocks: [
          `${B} is a service of ${c.name}, ${c.street}, ${c.city}, Estonia, registry code ${c.registry} ("we"). These terms apply when you use ${B} for your business ("you"). ${B} is made for businesses, not for consumers.`,
        ],
      },
      {
        h: '2. Early access',
        blocks: [
          `${B} is new. During early access we let venues in a few at a time, features may change, and the service may sometimes be unavailable. We tell you the prices before you pay for anything; the prices on our pricing page are the planned ones.`,
        ],
      },
      {
        h: '3. Your account and team',
        blocks: [
          'Use email addresses you can read and keep your password to yourself. You decide who in your team gets which access level and you are responsible for what they do in your venue. Keep API keys secret and revoke a key you think has leaked.',
        ],
      },
      {
        h: '4. Your guests’ data',
        blocks: [
          `You are the controller for your guests’ data; we process it for you under our data processing agreement, which is part of these terms. You make sure you may use the data and that your guests are informed, for example in your own privacy policy.`,
        ],
      },
      {
        h: '5. What is not allowed',
        blocks: [
          {
            list: [
              'anything illegal, misleading or harmful, or that breaks other people’s rights',
              'sending spam through the booking emails',
              'trying to break, overload or get around the limits of the service',
              'reselling the service or using it to build a competing one',
            ],
          },
          'If you break these rules we may pause or close your account. Where we can, we tell you first.',
        ],
      },
      {
        h: '6. AI search',
        blocks: [
          'The free-text search uses AI to understand what a guest writes. The times and prices it proposes always come from your real availability, but the reading of the text can be wrong. Guests see the offer before they book.',
        ],
      },
      {
        h: '7. Your content and export',
        blocks: [
          'What you put into the service stays yours. You allow us to store and process it only to run the service for you. You can export your venue at any time. When you close your account we delete your data without undue delay, unless the law requires us to keep it.',
        ],
      },
      {
        h: '8. Fees',
        blocks: [
          'Paid plans are billed in advance per month or per year. There is no fee per booking. Prices are net plus VAT where it applies. You can cancel at the end of each billing period.',
        ],
      },
      {
        h: '9. Liability',
        blocks: [
          'We are fully liable for damage we cause intentionally or through gross negligence, and for injury to life, body or health. Otherwise we are liable only for breaches of essential duties and only for damage that was typical and foreseeable, up to the fees you paid in the 12 months before the damage. During free early access our liability is limited as far as the law allows.',
        ],
      },
      {
        h: '10. Changes to these terms',
        blocks: ['If we change these terms, we email you at least 30 days before the change takes effect. If you don’t agree, you can close your account before then.'],
      },
      {
        h: '11. Law and court',
        blocks: [`Estonian law applies. The court is Harju County Court (Harju Maakohus) in Tallinn. Questions: ${c.support}`],
      },
    ],
  },
  dpa: {
    h1: 'Data processing agreement',
    updated: `Version of 10 December 2026 (${DPA_VERSION})`,
    sections: [
      {
        blocks: [
          `This agreement under Art. 28 GDPR is between the venue that uses ${B} (“you”, the controller) and ${c.name}, ${c.street}, ${c.city}, Estonia, registry code ${c.registry} (“we”, the processor). It is part of our terms of use. An admin of your venue accepts it in the app under Settings → Data protection; we record who accepted which version and when. It covers all personal data we process for you. Where it conflicts with the terms of use, this agreement prevails.`,
        ],
      },
      {
        h: '1. Subject and duration',
        blocks: [
          `We process personal data for you to provide ${B}: the reservation book, the booking widget, emails to your guests and team, guest records, exports, backups and support. The agreement runs as long as we provide the service to your venue. The duties on confidentiality and deletion continue as long as we hold your data.`,
        ],
      },
      {
        h: '2. Nature and purpose',
        blocks: [
          'We store, organise, display, search, send, export, back up and delete data, only to run the service for you as you set it up. We do not use your data for our own purposes, do not sell it, and do not use guest data or bookings to train AI models.',
        ],
      },
      {
        h: '3. Data and people concerned',
        blocks: [
          {
            list: [
              'Your guests: name, email address, phone numbers, company and postal address (where your forms ask for them), language, bookings (date, time, offer, number of guests, price, deposit and payment status), notes and answers to your booking form’s own fields, files attached to bookings, notes your team keeps about guests, and the emails sent to them with their delivery status.',
              'Your team: name, email address, role, sign-in data, and the log of who changed which booking.',
              'What guests type into the free-text search (what they are looking for). Email addresses and phone numbers are removed from it before it is processed.',
            ],
          },
          'You decide what your booking forms ask. Please do not ask for health data or other special categories of data (Art. 9 GDPR) unless you need them.',
        ],
      },
      {
        h: '4. Your instructions',
        blocks: [
          'We process the data only on your documented instructions: this agreement, the terms of use, what you set up and do in the app or through the API, and written requests from your venue’s admins. We follow other instructions only where EU or member state law requires it, and then tell you beforehand unless that law forbids it. If we think an instruction breaks data protection law, we tell you and may wait until you confirm or change it.',
        ],
      },
      {
        h: '5. Confidentiality',
        blocks: [
          'Everyone at our company who can access your data is bound to confidentiality. Our staff look at a venue’s guest data only for support you asked for, to keep the service running and secure, or where the law requires it. Each time, they first record why; your admins see this log (who, when, why) in the app under Settings → Data protection.',
        ],
      },
      {
        h: '6. Security',
        blocks: [
          'We take the technical and organisational measures in Annex 1 (Art. 32 GDPR) and keep them up to date. We may change them as long as the level of protection does not go down.',
        ],
      },
      {
        h: '7. Sub-processors',
        blocks: [
          'You allow us to use the sub-processors in Annex 2. We tell your venue’s admins by email at least 30 days before we add or replace one. Within that time you may object for an important data protection reason; if we cannot resolve it, you may end the contract before the change takes effect.',
          'We bind every sub-processor by contract to the same data protection duties as in this agreement and remain responsible to you for them. Data leaves the EU/EEA only with the safeguards of Art. 44 ff. GDPR: an adequacy decision (including the EU-US Data Privacy Framework) or the EU standard contractual clauses.',
        ],
      },
      {
        h: '8. Helping you',
        blocks: [
          'The app lets you look up, correct, export and erase a guest’s data, so you can answer your guests’ requests. If a guest contacts us directly, we pass the request on to you without undue delay and do not answer it ourselves. We help you with security, breach notifications, data protection impact assessments and consulting the authority (Art. 32 to 36 GDPR), with the information we have.',
        ],
      },
      {
        h: '9. Data breaches',
        blocks: [
          'If a breach affects your data, we tell your venue’s admins by email without undue delay, where possible within 48 hours of becoming aware of it. We say what we know: what happened, which kinds of data and roughly how many people and records are affected, the likely consequences and what we have done. We add details as we learn them.',
        ],
      },
      {
        h: '10. Return and deletion',
        blocks: [
          'You can export your venue’s data at any time: bookings, guests and a complete backup. When the service for your venue ends, we delete its data within 30 days, unless EU or member state law requires us to keep it. Copies in backups are deleted when those backups expire, at the latest 30 days later. On request we confirm the deletion in writing.',
        ],
      },
      {
        h: '11. Proof and audits',
        blocks: [
          'We give you the information you need to check that we keep to this agreement and Art. 28 GDPR, and answer your written questions. You, or an auditor bound to confidentiality, may inspect our compliance after at least 30 days’ notice, during business hours and without disrupting operations, normally at most once a year unless there was a breach or an authority requires it. Each side bears its own costs.',
        ],
      },
      {
        h: '12. Final provisions',
        blocks: [
          'Liability is as in the terms of use; Art. 82 GDPR is unaffected. Estonian law applies and the court is Harju County Court (Harju Maakohus) in Tallinn, as in the terms. If a provision is invalid, the rest remains in force. If we change this agreement we write to you at least 30 days before; sub-processor changes follow section 7.',
        ],
      },
      {
        h: 'Annex 1: Technical and organisational measures',
        blocks: [
          {
            list: [
              'Location: all data is stored and processed in the EU (France), on servers run by Scaleway SAS.',
              'Encryption: every connection is encrypted (TLS), including between our servers and the database.',
              'Separation: every record belongs to one venue, and every request is checked against the venues the user belongs to. The database tables can only be read and written with the service’s secret key.',
              'Access control: personal logins, roles per venue that your admins assign, API keys per venue with a limited scope, stored only as hashes and revocable at any time.',
              'Our staff: access to the platform is limited to a few named administrators. Opening a venue’s data requires a reason, is logged and lasts two hours; the venue’s admins can see the log.',
              'Data minimisation: contact details are removed from free-text searches before the AI model sees them; confirmation links and keys are stored only as hashes; server logs are kept for at most 30 days.',
              'Integrity: changes to bookings are logged with who made them and when.',
              'Availability: every venue is backed up every night; backups are kept for 30 days and can be restored by the venue.',
              'Abuse protection: rate limits and a robot check on public forms and sign-in.',
              `Incidents: security reports to ${c.security}; data breaches are handled as in section 9.`,
              'Review: we review these measures when the service changes, and at least once a year.',
            ],
          },
        ],
      },
      {
        h: 'Annex 2: Sub-processors',
        blocks: [
          {
            list: [
              'Scaleway SAS, France: hosting of our servers, the database (Eurobase, our own platform), file storage and backups; where switched on, the AI model for the free-text search.',
              'Resend, Inc., USA: sending emails to your guests and team (recipient address and the content of the email). EU standard contractual clauses. We plan to move to an EU email provider before the public launch.',
              'Features & Labels, Inc. (fal.ai), USA: the AI model for the free-text search in the booking widget. It receives the text a guest types, with email addresses and phone numbers removed, and your offers and free times. EU standard contractual clauses.',
            ],
          },
          'Deposits: if you take deposits, guests pay into your own Mollie account. Mollie B.V. is your payment provider under your own contract with Mollie, not our sub-processor.',
        ],
      },
    ],
  },
};

const de = {
  'legal-notice': {
    h1: 'Impressum',
    updated: 'Stand: 8. Dezember 2026',
    sections: [
      {
        blocks: [
          `${B} ist ein Dienst der`,
          {
            list: [
              `${c.name}, Gesellschaft mit beschränkter Haftung nach estnischem Recht (osaühing)`,
              `${c.street}, ${c.city}, Estland`,
              `Registernummer ${c.registry} (Estnisches Handelsregister, äriregister)`,
              'Nicht umsatzsteuerlich registriert (unter der estnischen Schwelle von 40.000 €)',
              'Stammkapital: 1 €',
              'Örtliche Kontaktperson: E-Residency Hub OÜ (§631 estnisches Handelsgesetzbuch)',
            ],
          },
        ],
      },
      {
        h: 'Kontakt',
        blocks: [
          {
            list: [
              `Fragen zu ${B}: ${c.support}`,
              `Allgemein und förmliche Mitteilungen: ${c.email}`,
              `Datenschutz: ${c.dpo}`,
              `Sicherheitslücken: ${c.security}`,
              `Meldungen von Missbrauch und Kontaktstelle nach EU Digital Services Act: ${c.abuse}`,
            ],
          },
        ],
      },
      {
        h: 'Verantwortlich für den Inhalt',
        blocks: [`${c.name}, Anschrift wie oben, vertreten durch ihre Vorstandsmitglieder laut estnischem Handelsregister.`],
      },
      {
        h: 'Angaben nach estnischem Recht',
        blocks: [
          'Veröffentlicht nach §4 des estnischen Gesetzes über Dienste der Informationsgesellschaft (Infoühiskonna teenuse seadus) und der E-Commerce-Richtlinie (2000/31/EG). Wir sind nicht verpflichtet und nicht bereit, an Streitbeilegungsverfahren vor einer Verbraucherschlichtungsstelle teilzunehmen.',
        ],
      },
    ],
  },
  privacy: {
    h1: 'Datenschutzerklärung',
    updated: 'Stand: 2. Januar 2027',
    sections: [
      {
        h: '1. Wer verantwortlich ist',
        blocks: [
          `${B} wird von der ${c.name}, ${c.street}, ${c.city}, Estland, Registernummer ${c.registry} („wir“) betrieben. Für die Daten in den Abschnitten 2 bis 4 sind wir Verantwortliche. Fragen zu Ihren Daten richten Sie an ${c.dpo}.`,
        ],
      },
      {
        h: '2. Besuch dieser Website',
        blocks: [
          'Wenn Sie eine Seite öffnen, erhalten unsere Server Ihre IP-Adresse, Ihren Browsertyp, die aufgerufene Seite und die Uhrzeit. Wir nutzen das, um die Seite auszuliefern und den Dienst vor Missbrauch zu schützen (Art. 6 Abs. 1 lit. f DSGVO, berechtigtes Interesse). Server-Logs werden höchstens 30 Tage aufbewahrt.',
          'Diese Website setzt keine Cookies und nutzt keine Analyse-, Werbe- oder Social-Media-Tracker. Schriften und Skripte kommen von unseren eigenen Servern. Die Live-Demo des Buchungs-Widgets läuft mit Testdaten: Was Sie dort eingeben, wird nach etwa einer Stunde gelöscht; Kopien in unseren Sicherungen werden gelöscht, wenn diese ablaufen. Vor einer Frage an die Freitext-Suche löst Ihr Browser eine kleine Rechenaufgabe unseres Servers (Roboter-Prüfung); dabei ist kein Dritter beteiligt und es wird nichts über Sie gespeichert.',
          'Wenn Sie sich anmelden, speichert Ihr Browser Ihre Anmeldung im lokalen Speicher, bis Sie sich abmelden. Das ist für die Anmeldung nötig (Art. 6 Abs. 1 lit. b DSGVO).',
          'Die Startseite zeigt ein Video, das bei YouTube liegt (Google Ireland Limited, Gordon House, Barrow Street, Dublin 4, Irland). Bevor Sie auf Abspielen klicken, wird nichts von YouTube geladen. Wenn Sie auf Abspielen klicken, lädt Ihr Browser das Video von youtube-nocookie.com; Google erhält dann mindestens Ihre IP-Adresse und welches Video Sie ansehen, kann Informationen auf Ihrem Gerät speichern und Daten in den USA verarbeiten. Rechtsgrundlage ist Ihre Einwilligung durch den Klick auf Abspielen (Art. 6 Abs. 1 lit. a DSGVO, § 25 Abs. 1 TDDDG); Sie erteilen sie bei jedem Abspielen neu. Mehr dazu in der Datenschutzerklärung von Google: https://policies.google.com/privacy.',
        ],
      },
      {
        h: '3. Die Warteliste',
        blocks: [
          'Wenn Sie sich in die Warteliste eintragen, speichern wir Ihre E-Mail-Adresse, Ihre Sprache, die Art Ihres Betriebs, falls Sie sie angeben, die Seite der Anmeldung, die Version des Textes, dem Sie zugestimmt haben, und wann Sie sich eingetragen und bestätigt haben.',
          `Wir nutzen das, um Ihre Adresse zu bestätigen, Sie zu ${B} einzuladen und Ihnen ab und zu Neuigkeiten zu schreiben (Art. 6 Abs. 1 lit. a DSGVO, Einwilligung). Sie können Ihre Einwilligung jederzeit widerrufen und die Liste verlassen, indem Sie auf eine unserer E-Mails antworten oder an ${c.dpo} schreiben; das berührt nicht, was wir vorher getan haben.`,
          'Ihre Adresse zählt erst, wenn Sie den Bestätigungslink aus unserer E-Mail angeklickt haben. Nicht innerhalb von 7 Tagen bestätigte Adressen werden automatisch gelöscht. Bestätigte Einträge behalten wir, bis Sie die Liste verlassen, höchstens 24 Monate nach der Anmeldung. Bestätigungslinks speichern wir nur verschlüsselt (gehasht).',
          'Gegen Missbrauch des Formulars zählen wir Anmeldungen pro IP-Adresse für kurze Zeit, nur im Arbeitsspeicher.',
        ],
      },
      {
        h: '3a. Die App ausprobieren',
        blocks: [
          'Sobald Sie Ihre Adresse bestätigt haben, schicken wir Ihnen einen Zugang zur Demo: Ihre Adresse und ein einfaches Passwort. Das Passwort speichern wir nur verschlüsselt (gehasht) beim Eintrag in der Warteliste und löschen es mit ihm.',
          'Bei jeder Anmeldung bekommen Sie Ihre eigene Kopie einer Demo-Location mit erfundenen Buchungen. Alles, was Sie dort ändern, wird beim Abmelden gelöscht, spätestens 8 Stunden nach der Anmeldung. Ihr Browser behält die Demo-Anmeldung nur in diesem Tab (Session Storage).',
          `Wenn Sie uns mit „Fragt uns!“ in der App oder „Fragen Sie uns!“ auf dieser Website eine Frage schicken, speichern wir sie mit Ihrer E-Mail-Adresse, der Seite oder dem Bereich der App, in dem Sie waren, und Ihrer Sprache, um Ihnen zu antworten (Art. 6 Abs. 1 lit. b DSGVO). Fragen löschen wir nach einem Jahr, oder früher, wenn Sie uns an ${c.dpo} darum bitten.`,
          'Gegen das Erraten von Passwörtern zählen wir Anmeldeversuche pro Adresse und pro IP-Adresse für kurze Zeit, nur im Arbeitsspeicher.',
        ],
      },
      {
        h: '4. Ihr Konto',
        blocks: [
          `Wenn Sie ein Konto haben, verarbeiten wir Ihre E-Mail-Adresse, Ihre Anmeldedaten und die Betriebe, zu denen Sie gehören, damit ${B} für Sie funktioniert (Art. 6 Abs. 1 lit. b DSGVO). Wir behalten sie, bis Sie Ihr Konto löschen.`,
        ],
      },
      {
        h: '5. Daten Ihrer Gäste (Verarbeitung für Betriebe)',
        blocks: [
          `Betriebe nutzen ${B}, um Buchungen ihrer Gäste anzunehmen: Namen, E-Mail-Adressen, Telefonnummern, Notizen und die Buchungen selbst. Für diese Daten ist der Betrieb Verantwortlicher; wir verarbeiten sie in seinem Auftrag nach einem Auftragsverarbeitungsvertrag (Art. 28 DSGVO). Gäste richten Anfragen zu ihren Daten an den Betrieb; wir helfen ihm bei der Antwort (Export und Löschung sind eingebaut).`,
          'Wir nutzen Gästedaten und Buchungen nicht, um KI-Modelle zu trainieren.',
        ],
      },
      {
        h: '6. Dienste, die wir nutzen',
        blocks: [
          'Jeder Dienstleister bekommt nur, was er für seine Aufgabe braucht:',
          {
            list: [
              'Eurobase, unsere eigene Plattform, gehostet von Scaleway SAS (Frankreich): speichert alle Daten, Dateien und Sicherungen und übernimmt die Anmeldung.',
              'Scaleway SAS (Frankreich): betreibt unsere Server.',
              'Features & Labels, Inc. (fal.ai, USA) und, wo eingeschaltet, Scaleway SAS (Frankreich): betreiben das KI-Modell von Mistral hinter der Freitextsuche im Buchungs-Widget. Sie erhalten den Text, den ein Gast eintippt, ohne E-Mail-Adressen und Telefonnummern, sowie die Angebote und freien Zeiten des Betriebs.',
              'Resend, Inc. (USA): versendet E-Mails, etwa die Bestätigung der Warteliste und Buchungs-E-Mails. Resend erhält die Adresse und den Inhalt der E-Mail. Vor dem offiziellen Start wechseln wir zu einem E-Mail-Anbieter in der EU.',
              'Mollie B.V. (Niederlande), sobald Zahlungen live sind: wickelt Anzahlungen direkt für den Betrieb ab.',
            ],
          },
          'Außerdem können wir Daten an zur Verschwiegenheit verpflichtete Berater weitergeben und an Behörden, wo das Gesetz es verlangt.',
        ],
      },
      {
        h: '7. Übermittlung außerhalb der EU',
        blocks: [
          'Alle Daten werden in der EU (Frankreich) gespeichert. Zwei Dienstleister sitzen außerhalb der EU, beide in den USA: Resend für den E-Mail-Versand und fal.ai für die Freitextsuche. Die Übermittlung stützt sich auf die EU-Standardvertragsklauseln und, wo der Anbieter zertifiziert ist, auf das EU-US Data Privacy Framework. Wenn Sie das Video auf der Startseite abspielen, kann auch Google Daten in den USA verarbeiten (siehe Abschnitt 2).',
        ],
      },
      {
        h: '8. Ihre Rechte',
        blocks: [
          `Nach der DSGVO können Sie Auskunft über Ihre Daten verlangen, sie berichtigen oder löschen lassen, ihre Verarbeitung einschränken oder ihr widersprechen, sie in einem maschinenlesbaren Format erhalten und Einwilligungen jederzeit widerrufen. Schreiben Sie an ${c.dpo}. Wir antworten innerhalb eines Monats und kostenlos.`,
          'Sie können sich auch bei einer Datenschutzbehörde beschweren. Unsere ist die estnische Datenschutzaufsicht (Andmekaitse Inspektsioon), Tatari 39, 10134 Tallinn, www.aki.ee. Sie können sich auch an die Behörde des EU-Landes wenden, in dem Sie leben oder arbeiten.',
          'Wir treffen keine automatisierten Entscheidungen über Sie, die rechtliche oder ähnlich erhebliche Wirkung haben.',
        ],
      },
      {
        h: '9. Sicherheit',
        blocks: [
          'Alle Verbindungen sind verschlüsselt (TLS). Die Daten jedes Betriebs sind getrennt, der Zugriff ist nach Rollen begrenzt, API-Schlüssel und Bestätigungslinks speichern wir nur als Hash, und jeder Betrieb wird jede Nacht gesichert. Wenn eine Datenpanne voraussichtlich ein hohes Risiko für Sie bedeutet, informieren wir Sie unverzüglich.',
        ],
      },
      {
        h: '10. Änderungen',
        blocks: ['Wenn wir diese Erklärung wesentlich ändern, veröffentlichen wir die neue Fassung hier und informieren Kontoinhaber vorher per E-Mail.'],
      },
    ],
  },
  terms: {
    h1: 'Nutzungsbedingungen',
    updated: 'Stand: 8. Dezember 2026',
    sections: [
      {
        h: '1. Wer wir sind',
        blocks: [
          `${B} ist ein Dienst der ${c.name}, ${c.street}, ${c.city}, Estland, Registernummer ${c.registry} („wir“). Diese Bedingungen gelten, wenn Sie ${B} für Ihr Unternehmen nutzen („Sie“). ${B} richtet sich an Unternehmen, nicht an Verbraucher.`,
        ],
      },
      {
        h: '2. Early Access',
        blocks: [
          `${B} ist neu. Im Early Access lassen wir Betriebe nach und nach hinein, Funktionen können sich ändern, und der Dienst kann zeitweise nicht verfügbar sein. Wir nennen Ihnen die Preise, bevor Sie etwas bezahlen; die Preise auf unserer Preisseite sind die geplanten.`,
        ],
      },
      {
        h: '3. Ihr Konto und Ihr Team',
        blocks: [
          'Nutzen Sie E-Mail-Adressen, die Sie lesen können, und geben Sie Ihr Passwort nicht weiter. Sie entscheiden, wer in Ihrem Team welche Zugriffsstufe bekommt, und sind für deren Handeln in Ihrem Betrieb verantwortlich. Halten Sie API-Schlüssel geheim und widerrufen Sie einen Schlüssel, der bekannt geworden sein könnte.',
        ],
      },
      {
        h: '4. Daten Ihrer Gäste',
        blocks: [
          `Für die Daten Ihrer Gäste sind Sie Verantwortlicher; wir verarbeiten sie für Sie nach unserem Auftragsverarbeitungsvertrag, der Teil dieser Bedingungen ist. Sie stellen sicher, dass Sie die Daten nutzen dürfen und Ihre Gäste informiert sind, etwa in Ihrer eigenen Datenschutzerklärung.`,
        ],
      },
      {
        h: '5. Was nicht erlaubt ist',
        blocks: [
          {
            list: [
              'alles Rechtswidrige, Irreführende oder Schädliche oder was Rechte anderer verletzt',
              'Spam über die Buchungs-E-Mails versenden',
              'versuchen, den Dienst zu stören, zu überlasten oder seine Grenzen zu umgehen',
              'den Dienst weiterverkaufen oder damit einen konkurrierenden Dienst bauen',
            ],
          },
          'Bei Verstößen können wir Ihr Konto pausieren oder schließen. Wo möglich, sagen wir es Ihnen vorher.',
        ],
      },
      {
        h: '6. KI-Suche',
        blocks: [
          'Die Freitextsuche nutzt KI, um zu verstehen, was ein Gast schreibt. Zeiten und Preise kommen immer aus Ihrer echten Verfügbarkeit, aber das Lesen des Textes kann danebenliegen. Gäste sehen das Angebot, bevor sie buchen.',
        ],
      },
      {
        h: '7. Ihre Inhalte und Export',
        blocks: [
          'Was Sie in den Dienst eingeben, bleibt Ihres. Sie erlauben uns, es nur zu speichern und zu verarbeiten, um den Dienst für Sie zu betreiben. Sie können Ihren Betrieb jederzeit exportieren. Wenn Sie Ihr Konto schließen, löschen wir Ihre Daten unverzüglich, soweit uns kein Gesetz zur Aufbewahrung verpflichtet.',
        ],
      },
      {
        h: '8. Entgelte',
        blocks: [
          'Bezahlte Tarife werden im Voraus pro Monat oder pro Jahr abgerechnet. Es gibt keine Gebühr pro Buchung. Preise sind netto zuzüglich gegebenenfalls anfallender Umsatzsteuer. Sie können zum Ende jedes Abrechnungszeitraums kündigen.',
        ],
      },
      {
        h: '9. Haftung',
        blocks: [
          'Wir haften unbeschränkt für Vorsatz und grobe Fahrlässigkeit sowie für Schäden an Leben, Körper und Gesundheit. Im Übrigen haften wir nur für die Verletzung wesentlicher Pflichten und nur für typische, vorhersehbare Schäden, höchstens bis zur Höhe der Entgelte, die Sie in den 12 Monaten vor dem Schaden gezahlt haben. Im kostenlosen Early Access ist unsere Haftung so weit beschränkt, wie das Gesetz es erlaubt.',
        ],
      },
      {
        h: '10. Änderungen dieser Bedingungen',
        blocks: ['Wenn wir diese Bedingungen ändern, schreiben wir Ihnen mindestens 30 Tage vorher. Wenn Sie nicht einverstanden sind, können Sie Ihr Konto vorher schließen.'],
      },
      {
        h: '11. Recht und Gerichtsstand',
        blocks: [`Es gilt estnisches Recht. Gerichtsstand ist das Kreisgericht Harju (Harju Maakohus) in Tallinn. Fragen: ${c.support}`],
      },
    ],
  },
  dpa: {
    h1: 'Auftragsverarbeitungsvertrag',
    updated: `Fassung vom 10. Dezember 2026 (${DPA_VERSION})`,
    sections: [
      {
        blocks: [
          `Dieser Vertrag nach Art. 28 DSGVO gilt zwischen dem Betrieb, der ${B} nutzt („Sie“, Verantwortlicher), und der ${c.name}, ${c.street}, ${c.city}, Estland, Registernummer ${c.registry} („wir“, Auftragsverarbeiter). Er ist Teil unserer Nutzungsbedingungen. Eine Person mit Admin-Rechten Ihres Betriebs nimmt ihn in der App unter Einstellungen → Datenschutz an; wir speichern, wer welche Fassung wann angenommen hat. Er gilt für alle personenbezogenen Daten, die wir für Sie verarbeiten. Bei Widersprüchen zu den Nutzungsbedingungen geht dieser Vertrag vor.`,
        ],
      },
      {
        h: '1. Gegenstand und Dauer',
        blocks: [
          `Wir verarbeiten personenbezogene Daten für Sie, um ${B} bereitzustellen: das Reservierungsbuch, das Buchungs-Widget, E-Mails an Ihre Gäste und Ihr Team, Gästedaten, Exporte, Sicherungen und Support. Der Vertrag läuft, solange wir den Dienst für Ihren Betrieb erbringen. Die Pflichten zu Vertraulichkeit und Löschung gelten, solange wir Ihre Daten haben.`,
        ],
      },
      {
        h: '2. Art und Zweck',
        blocks: [
          'Wir speichern, ordnen, zeigen, durchsuchen, versenden, exportieren, sichern und löschen Daten, nur um den Dienst so für Sie zu betreiben, wie Sie ihn einrichten. Wir nutzen Ihre Daten nicht für eigene Zwecke, verkaufen sie nicht und trainieren mit Gästedaten oder Buchungen keine KI-Modelle.',
        ],
      },
      {
        h: '3. Daten und betroffene Personen',
        blocks: [
          {
            list: [
              'Ihre Gäste: Name, E-Mail-Adresse, Telefonnummern, Firma und Postanschrift (wo Ihre Formulare danach fragen), Sprache, Buchungen (Datum, Uhrzeit, Angebot, Personenzahl, Preis, Anzahlung und Zahlungsstatus), Anmerkungen und Antworten auf die eigenen Felder Ihres Buchungsformulars, an Buchungen angehängte Dateien, Notizen Ihres Teams zu Gästen sowie die an sie gesendeten E-Mails mit Zustellstatus.',
              'Ihr Team: Name, E-Mail-Adresse, Rolle, Anmeldedaten und das Protokoll, wer welche Buchung geändert hat.',
              'Was Gäste in die Freitextsuche schreiben (wonach sie suchen). E-Mail-Adressen und Telefonnummern werden vor der Verarbeitung daraus entfernt.',
            ],
          },
          'Sie entscheiden, wonach Ihre Buchungsformulare fragen. Bitte fragen Sie nicht nach Gesundheitsdaten oder anderen besonderen Kategorien (Art. 9 DSGVO), wenn Sie sie nicht brauchen.',
        ],
      },
      {
        h: '4. Ihre Weisungen',
        blocks: [
          'Wir verarbeiten die Daten nur auf Ihre dokumentierte Weisung: diesen Vertrag, die Nutzungsbedingungen, was Sie in der App oder über die API einrichten und tun, und schriftliche Anfragen der Admins Ihres Betriebs. Andere Weisungen befolgen wir nur, wo EU-Recht oder das Recht eines Mitgliedstaats es verlangt, und teilen Ihnen das vorher mit, sofern das Recht es nicht verbietet. Halten wir eine Weisung für datenschutzwidrig, sagen wir es Ihnen und dürfen warten, bis Sie sie bestätigen oder ändern.',
        ],
      },
      {
        h: '5. Vertraulichkeit',
        blocks: [
          'Alle in unserem Unternehmen, die auf Ihre Daten zugreifen können, sind zur Vertraulichkeit verpflichtet. Wir sehen uns Gästedaten eines Betriebs nur für Support an, um den Sie gebeten haben, um den Dienst lauffähig und sicher zu halten, oder wo das Gesetz es verlangt. Jedes Mal halten wir vorher den Grund fest; Ihre Admins sehen dieses Protokoll (wer, wann, warum) in der App unter Einstellungen → Datenschutz.',
        ],
      },
      {
        h: '6. Sicherheit',
        blocks: [
          'Wir treffen die technischen und organisatorischen Maßnahmen aus Anlage 1 (Art. 32 DSGVO) und halten sie aktuell. Wir dürfen sie ändern, solange das Schutzniveau nicht sinkt.',
        ],
      },
      {
        h: '7. Unterauftragsverarbeiter',
        blocks: [
          'Sie erlauben uns, die Unterauftragsverarbeiter aus Anlage 2 einzusetzen. Wir informieren die Admins Ihres Betriebs mindestens 30 Tage vorher per E-Mail, bevor wir einen hinzufügen oder ersetzen. In dieser Zeit können Sie aus wichtigem datenschutzrechtlichem Grund widersprechen; finden wir keine Lösung, können Sie den Vertrag beenden, bevor die Änderung wirksam wird.',
          'Wir verpflichten jeden Unterauftragsverarbeiter vertraglich auf dieselben Datenschutzpflichten wie in diesem Vertrag und bleiben Ihnen gegenüber für ihn verantwortlich. Daten verlassen die EU/den EWR nur mit den Garantien der Art. 44 ff. DSGVO: einem Angemessenheitsbeschluss (einschließlich des EU-US Data Privacy Framework) oder den EU-Standardvertragsklauseln.',
        ],
      },
      {
        h: '8. Unterstützung',
        blocks: [
          'In der App können Sie die Daten eines Gastes einsehen, berichtigen, exportieren und löschen und so Anfragen Ihrer Gäste beantworten. Wendet sich ein Gast direkt an uns, leiten wir die Anfrage unverzüglich an Sie weiter und beantworten sie nicht selbst. Wir unterstützen Sie bei Sicherheit, Meldungen von Datenpannen, Datenschutz-Folgenabschätzungen und der Konsultation der Behörde (Art. 32 bis 36 DSGVO) mit den Informationen, die wir haben.',
        ],
      },
      {
        h: '9. Datenpannen',
        blocks: [
          'Betrifft eine Datenpanne Ihre Daten, informieren wir die Admins Ihres Betriebs unverzüglich per E-Mail, möglichst innerhalb von 48 Stunden, nachdem wir davon erfahren. Wir teilen mit, was wir wissen: was geschehen ist, welche Arten von Daten und ungefähr wie viele Personen und Datensätze betroffen sind, die wahrscheinlichen Folgen und was wir unternommen haben. Weitere Einzelheiten reichen wir nach.',
        ],
      },
      {
        h: '10. Rückgabe und Löschung',
        blocks: [
          'Sie können die Daten Ihres Betriebs jederzeit exportieren: Buchungen, Gäste und eine vollständige Sicherung. Endet der Dienst für Ihren Betrieb, löschen wir seine Daten innerhalb von 30 Tagen, soweit uns EU-Recht oder das Recht eines Mitgliedstaats nicht zur Aufbewahrung verpflichtet. Kopien in Sicherungen werden gelöscht, wenn diese ablaufen, spätestens 30 Tage später. Auf Wunsch bestätigen wir die Löschung schriftlich.',
        ],
      },
      {
        h: '11. Nachweise und Kontrollen',
        blocks: [
          'Wir stellen Ihnen die Informationen zur Verfügung, mit denen Sie prüfen können, dass wir diesen Vertrag und Art. 28 DSGVO einhalten, und beantworten Ihre schriftlichen Fragen. Sie oder ein zur Vertraulichkeit verpflichteter Prüfer dürfen dies nach mindestens 30 Tagen Vorankündigung während der Geschäftszeiten und ohne Störung des Betriebs kontrollieren, in der Regel höchstens einmal im Jahr, außer nach einer Datenpanne oder wenn eine Behörde es verlangt. Jede Seite trägt ihre eigenen Kosten.',
        ],
      },
      {
        h: '12. Schlussbestimmungen',
        blocks: [
          'Die Haftung richtet sich nach den Nutzungsbedingungen; Art. 82 DSGVO bleibt unberührt. Es gilt estnisches Recht, Gerichtsstand ist wie in den Nutzungsbedingungen das Kreisgericht Harju (Harju Maakohus) in Tallinn. Ist eine Bestimmung unwirksam, bleibt der Rest wirksam. Ändern wir diesen Vertrag, schreiben wir Ihnen mindestens 30 Tage vorher; Änderungen bei Unterauftragsverarbeitern folgen Abschnitt 7.',
        ],
      },
      {
        h: 'Anlage 1: Technische und organisatorische Maßnahmen',
        blocks: [
          {
            list: [
              'Standort: Alle Daten werden in der EU (Frankreich) gespeichert und verarbeitet, auf Servern der Scaleway SAS.',
              'Verschlüsselung: Jede Verbindung ist verschlüsselt (TLS), auch zwischen unseren Servern und der Datenbank.',
              'Trennung: Jeder Datensatz gehört zu genau einem Betrieb, und jede Anfrage wird gegen die Betriebe geprüft, zu denen die Person gehört. Die Datenbanktabellen sind nur mit dem geheimen Schlüssel des Dienstes les- und schreibbar.',
              'Zugriffskontrolle: persönliche Logins, Rollen pro Betrieb, die Ihre Admins vergeben, API-Schlüssel pro Betrieb mit begrenzten Rechten, nur als Hash gespeichert und jederzeit widerrufbar.',
              'Unser Personal: Zugriff auf die Plattform haben nur wenige namentlich bestimmte Administratoren. Das Öffnen der Daten eines Betriebs erfordert einen Grund, wird protokolliert und gilt zwei Stunden; die Admins des Betriebs können das Protokoll einsehen.',
              'Datenminimierung: Kontaktdaten werden aus Freitextsuchen entfernt, bevor das KI-Modell sie sieht; Bestätigungslinks und Schlüssel werden nur als Hash gespeichert; Server-Logs werden höchstens 30 Tage aufbewahrt.',
              'Integrität: Änderungen an Buchungen werden mit Person und Zeitpunkt protokolliert.',
              'Verfügbarkeit: Jeder Betrieb wird jede Nacht gesichert; Sicherungen werden 30 Tage aufbewahrt und können vom Betrieb wiederhergestellt werden.',
              'Missbrauchsschutz: Ratenbegrenzung und ein Roboter-Check bei öffentlichen Formularen und der Anmeldung.',
              `Vorfälle: Sicherheitsmeldungen an ${c.security}; Datenpannen werden nach Abschnitt 9 behandelt.`,
              'Überprüfung: Wir überprüfen diese Maßnahmen, wenn sich der Dienst ändert, mindestens aber einmal im Jahr.',
            ],
          },
        ],
      },
      {
        h: 'Anlage 2: Unterauftragsverarbeiter',
        blocks: [
          {
            list: [
              'Scaleway SAS, Frankreich: Betrieb unserer Server, der Datenbank (Eurobase, unsere eigene Plattform), Dateispeicher und Sicherungen; wo eingeschaltet, das KI-Modell für die Freitextsuche.',
              'Resend, Inc., USA: Versand von E-Mails an Ihre Gäste und Ihr Team (Empfängeradresse und Inhalt der E-Mail). EU-Standardvertragsklauseln. Vor dem offiziellen Start wechseln wir zu einem E-Mail-Anbieter in der EU.',
              'Features & Labels, Inc. (fal.ai), USA: das KI-Modell für die Freitextsuche im Buchungs-Widget. Es erhält den Text, den ein Gast eintippt, ohne E-Mail-Adressen und Telefonnummern, sowie Ihre Angebote und freien Zeiten. EU-Standardvertragsklauseln.',
            ],
          },
          'Anzahlungen: Wenn Sie Anzahlungen nehmen, zahlen Gäste auf Ihr eigenes Mollie-Konto. Die Mollie B.V. ist Ihr Zahlungsdienstleister nach Ihrem eigenen Vertrag mit Mollie, nicht unser Unterauftragsverarbeiter.',
        ],
      },
    ],
  },
};

// French version: a translation; where it differs, the English version
// prevails (said on each page, until a lawyer has reviewed it).
const NOTE_FR = ' · Traduction : en cas de divergence, la version anglaise fait foi.';

const fr = {
  'legal-notice': {
    h1: 'Mentions légales',
    updated: `Dernière mise à jour : 8 décembre 2026${NOTE_FR}`,
    sections: [
      {
        blocks: [
          `${B} est un service de`,
          {
            list: [
              `${c.name}, société à responsabilité limitée de droit estonien (osaühing)`,
              `${c.street}, ${c.city}, Estonie`,
              `Numéro d’immatriculation ${c.registry} (registre du commerce estonien, äriregister)`,
              'Non immatriculée à la TVA (en dessous du seuil estonien de 40 000 €)',
              'Capital social : 1 €',
              'Personne de contact locale : E-Residency Hub OÜ (Code de commerce estonien, § 631)',
            ],
          },
        ],
      },
      {
        h: 'Contact',
        blocks: [
          {
            list: [
              `Questions sur ${B} : ${c.support}`,
              `Demandes générales et notifications officielles : ${c.email}`,
              `Protection des données : ${c.dpo}`,
              `Problèmes de sécurité : ${c.security}`,
              `Signalements d’abus et point de contact du règlement européen sur les services numériques : ${c.abuse}`,
            ],
          },
        ],
      },
      {
        h: 'Responsable du contenu',
        blocks: [`${c.name}, à l’adresse ci-dessus, représentée par les membres de son directoire (juhatus) inscrits au registre du commerce estonien.`],
      },
      {
        h: 'Informations au titre du droit estonien',
        blocks: [
          'Publié en application de la loi estonienne sur les services de la société de l’information (Infoühiskonna teenuse seadus), § 4, et de la directive sur le commerce électronique (2000/31/CE). Nous ne sommes ni tenus ni disposés à participer à une procédure de règlement des litiges devant une instance de médiation de la consommation.',
        ],
      },
    ],
  },
  privacy: {
    h1: 'Politique de confidentialité',
    updated: `Dernière mise à jour : 2 janvier 2027${NOTE_FR}`,
    sections: [
      {
        h: '1. Qui est responsable',
        blocks: [
          `${B} est opéré par ${c.name}, ${c.street}, ${c.city}, Estonie, numéro d’immatriculation ${c.registry} (« nous »). Nous sommes responsables du traitement des données décrites aux sections 2 à 4. Pour toute question sur vos données, écrivez à ${c.dpo}.`,
        ],
      },
      {
        h: '2. Visite de ce site',
        blocks: [
          'Lorsque vous ouvrez une page, nos serveurs reçoivent votre adresse IP, le type de votre navigateur, la page demandée et l’heure. Nous les utilisons pour afficher la page et protéger le service contre les abus (art. 6, paragraphe 1, point f) du RGPD, intérêt légitime). Les journaux de serveur sont conservés 30 jours au maximum.',
          'Ce site ne dépose aucun cookie et n’utilise aucun outil d’analyse, de publicité ou de suivi des réseaux sociaux. Les polices et les scripts proviennent de nos propres serveurs. La démo en direct du widget de réservation fonctionne avec des données de test : ce que vous y saisissez est supprimé en une heure environ ; les copies dans nos sauvegardes sont supprimées à l’expiration de ces sauvegardes. Avant une question à la recherche en texte libre, votre navigateur résout un petit calcul envoyé par notre serveur (une vérification anti-robot) ; aucun tiers n’intervient et rien vous concernant n’est conservé à cette fin.',
          'Si vous vous connectez, votre navigateur conserve votre connexion dans son stockage local jusqu’à votre déconnexion. C’est nécessaire au fonctionnement de la connexion (art. 6, paragraphe 1, point b) du RGPD).',
          'La page d’accueil affiche une vidéo hébergée sur YouTube (Google Ireland Limited, Gordon House, Barrow Street, Dublin 4, Irlande). Tant que vous ne cliquez pas sur lecture, rien n’est chargé depuis YouTube. Lorsque vous cliquez sur lecture, votre navigateur charge la vidéo depuis youtube-nocookie.com ; Google reçoit alors au moins votre adresse IP et la vidéo que vous regardez, peut enregistrer des informations sur votre appareil et traiter des données aux États-Unis. La base juridique est votre consentement, donné en cliquant sur lecture (art. 6, paragraphe 1, point a) du RGPD) ; vous le donnez à nouveau à chaque lecture. Voir la politique de confidentialité de Google : https://policies.google.com/privacy.',
        ],
      },
      {
        h: '3. La liste d’attente',
        blocks: [
          'Lorsque vous rejoignez la liste d’attente, nous enregistrons votre adresse e-mail, votre langue, le type d’établissement si vous nous l’indiquez, la page sur laquelle vous vous êtes inscrit(e), la version du texte que vous avez accepté, ainsi que la date de votre inscription et de votre confirmation.',
          `Nous les utilisons pour confirmer votre adresse, vous inviter sur ${B} et vous écrire de temps en temps au sujet des nouveautés (art. 6, paragraphe 1, point a) du RGPD, consentement). Vous pouvez retirer votre consentement et quitter la liste à tout moment en répondant à l’un de nos e-mails ou en écrivant à ${c.dpo} ; ce retrait n’affecte pas la licéité du traitement effectué avant celui-ci.`,
          'Votre adresse ne compte qu’une fois que vous avez cliqué sur le lien de confirmation que nous vous envoyons. Les adresses non confirmées sous 7 jours sont supprimées automatiquement. Les inscriptions confirmées sont conservées jusqu’à ce que vous quittiez la liste, au plus 24 mois après votre inscription. Les liens de confirmation ne sont enregistrés que sous forme hachée (illisible).',
          'Pour empêcher l’utilisation abusive du formulaire, nous comptons les inscriptions par adresse IP pendant une courte durée, uniquement en mémoire.',
        ],
      },
      {
        h: '3a. Essayer l’application',
        blocks: [
          'Une fois votre adresse confirmée, nous vous envoyons par e-mail un accès à la démo : votre adresse et un mot de passe simple. Nous n’enregistrons le mot de passe que sous forme hachée (illisible), avec l’inscription sur la liste d’attente, et le supprimons avec elle.',
          'À chaque connexion, vous obtenez votre propre copie d’un établissement de démonstration avec des réservations fictives. Tout ce que vous y modifiez est supprimé à votre déconnexion, au plus tard 8 heures après votre connexion. Votre navigateur conserve la connexion à la démo uniquement dans cet onglet (stockage de session).',
          `Si vous nous envoyez une question via « Une question ? » (dans l’application ou sur ce site), nous l’enregistrons avec votre adresse e-mail, la page ou la partie de l’application où vous vous trouviez et votre langue, afin de vous répondre (art. 6, paragraphe 1, point b) du RGPD). Les questions sont supprimées au bout d’un an, ou plus tôt si vous nous le demandez à ${c.dpo}.`,
          'Pour empêcher de deviner les mots de passe, nous comptons les tentatives de connexion par adresse et par adresse IP pendant une courte durée, uniquement en mémoire.',
        ],
      },
      {
        h: '4. Votre compte',
        blocks: [
          `Si vous avez un compte, nous traitons votre adresse e-mail, vos données de connexion et les établissements auxquels vous appartenez, afin que ${B} fonctionne pour vous (art. 6, paragraphe 1, point b) du RGPD). Nous les conservons jusqu’à la suppression de votre compte.`,
        ],
      },
      {
        h: '5. Les données de vos clients (traitement pour les établissements)',
        blocks: [
          `Les établissements utilisent ${B} pour prendre les réservations de leurs clients : noms, adresses e-mail, numéros de téléphone, remarques et les réservations elles-mêmes. Pour ces données, l’établissement est responsable du traitement et nous les traitons pour son compte, dans le cadre d’un accord de traitement des données (art. 28 du RGPD). Les clients doivent adresser leurs demandes concernant leurs données à l’établissement ; nous aidons l’établissement à y répondre (l’export et l’effacement sont intégrés).`,
          'Nous n’utilisons pas les données des clients ni les réservations pour entraîner des modèles d’IA.',
        ],
      },
      {
        h: '6. Services que nous utilisons',
        blocks: [
          'Chaque prestataire ne reçoit que ce dont il a besoin pour sa tâche :',
          {
            list: [
              'Eurobase, notre propre plateforme, hébergée par Scaleway SAS (France) : stocke toutes les données, fichiers et sauvegardes, et gère la connexion.',
              'Scaleway SAS (France) : exploite nos serveurs.',
              'Features & Labels, Inc. (fal.ai, États-Unis) et, lorsque cette option est activée, Scaleway SAS (France) : exécutent le modèle d’IA de Mistral derrière la recherche en texte libre du widget de réservation. Ils reçoivent le texte saisi par un client, sans les adresses e-mail ni les numéros de téléphone, ainsi que les formules et les horaires libres de l’établissement.',
              'Resend, Inc. (États-Unis) : envoie les e-mails, comme la confirmation de la liste d’attente et les e-mails de réservation. Il reçoit l’adresse du destinataire et le contenu de l’e-mail. Nous passerons à un prestataire d’e-mail européen avant le lancement public.',
              'Mollie B.V. (Pays-Bas), une fois les paiements en service : traite les acomptes directement pour l’établissement.',
            ],
          },
          'Nous pouvons également communiquer des données à des conseillers professionnels tenus à la confidentialité, et aux autorités lorsque la loi l’exige.',
        ],
      },
      {
        h: '7. Transferts hors de l’UE',
        blocks: [
          'Toutes les données sont stockées dans l’UE (France). Deux prestataires se trouvent hors de l’UE, tous deux aux États-Unis : Resend, pour l’envoi des e-mails, et fal.ai, pour la recherche en texte libre. Les transferts reposent sur les clauses contractuelles types de l’UE et, lorsque le prestataire est certifié, sur le cadre de protection des données UE–États-Unis (Data Privacy Framework). Si vous lancez la vidéo de la page d’accueil, Google peut également traiter des données aux États-Unis (voir section 2).',
        ],
      },
      {
        h: '8. Vos droits',
        blocks: [
          `En vertu du RGPD, vous pouvez nous demander une copie de vos données, leur rectification ou leur effacement, la limitation de leur traitement, vous opposer à leur traitement, les recevoir dans un format lisible par machine (portabilité) et retirer votre consentement à tout moment. Écrivez à ${c.dpo}. Nous répondons dans un délai d’un mois et gratuitement.`,
          'Vous pouvez également introduire une réclamation auprès d’une autorité de protection des données. La nôtre est l’Inspection estonienne de la protection des données (Andmekaitse Inspektsioon), Tatari 39, 10134 Tallinn, www.aki.ee. Vous pouvez aussi vous adresser à l’autorité du pays de l’UE où vous vivez ou travaillez, par exemple la CNIL en France ou l’Autorité de protection des données en Belgique.',
          'Nous ne prenons à votre sujet aucune décision automatisée produisant des effets juridiques ou des effets similaires importants.',
        ],
      },
      {
        h: '9. Sécurité',
        blocks: [
          'Toutes les communications sont chiffrées (TLS). Les données de chaque établissement sont séparées, l’accès est limité selon le rôle, les clés API et les liens de confirmation ne sont enregistrés que sous forme hachée, et les établissements sont sauvegardés chaque nuit. Si une violation de données est susceptible de vous exposer à un risque élevé, nous vous en informons dans les meilleurs délais.',
        ],
      },
      {
        h: '10. Modifications',
        blocks: ['Si nous modifions cette politique de manière importante, nous publions la nouvelle version ici et en informons les titulaires de compte par e-mail avant son entrée en vigueur.'],
      },
    ],
  },
  terms: {
    h1: 'Conditions d’utilisation',
    updated: `Dernière mise à jour : 8 décembre 2026${NOTE_FR}`,
    sections: [
      {
        h: '1. Qui nous sommes',
        blocks: [
          `${B} est un service de ${c.name}, ${c.street}, ${c.city}, Estonie, numéro d’immatriculation ${c.registry} (« nous »). Les présentes conditions s’appliquent lorsque vous utilisez ${B} pour votre entreprise (« vous »). ${B} est destiné aux professionnels, et non aux consommateurs.`,
        ],
      },
      {
        h: '2. Accès anticipé',
        blocks: [
          `${B} est nouveau. Pendant l’accès anticipé, nous ouvrons le service aux établissements progressivement, les fonctionnalités peuvent évoluer et le service peut parfois être indisponible. Nous vous communiquons les prix avant que vous ne payiez quoi que ce soit ; les prix de notre page de tarifs sont les prix prévus.`,
        ],
      },
      {
        h: '3. Votre compte et votre équipe',
        blocks: [
          'Utilisez des adresses e-mail que vous consultez et gardez votre mot de passe pour vous. Vous décidez du niveau d’accès de chaque membre de votre équipe et vous êtes responsable de ce qu’ils font dans votre établissement. Gardez les clés API secrètes et révoquez toute clé que vous pensez compromise.',
        ],
      },
      {
        h: '4. Les données de vos clients',
        blocks: [
          `Vous êtes responsable du traitement des données de vos clients ; nous les traitons pour vous dans le cadre de notre accord de traitement des données, qui fait partie des présentes conditions. Vous vous assurez d’avoir le droit d’utiliser ces données et que vos clients en sont informés, par exemple dans votre propre politique de confidentialité.`,
        ],
      },
      {
        h: '5. Ce qui est interdit',
        blocks: [
          {
            list: [
              'tout ce qui est illégal, trompeur ou nuisible, ou qui porte atteinte aux droits d’autrui',
              'envoyer du spam via les e-mails de réservation',
              'tenter de compromettre ou de surcharger le service, ou d’en contourner les limites',
              'revendre le service ou l’utiliser pour en créer un concurrent',
            ],
          },
          'Si vous enfreignez ces règles, nous pouvons suspendre ou fermer votre compte. Dans la mesure du possible, nous vous prévenons d’abord.',
        ],
      },
      {
        h: '6. Recherche par IA',
        blocks: [
          'La recherche en texte libre utilise l’IA pour comprendre ce qu’écrit un client. Les horaires et les prix proposés proviennent toujours de vos disponibilités réelles, mais l’interprétation du texte peut être erronée. Les clients voient l’offre avant de réserver.',
        ],
      },
      {
        h: '7. Votre contenu et son export',
        blocks: [
          'Ce que vous mettez dans le service reste à vous. Vous nous autorisez à le stocker et à le traiter uniquement pour faire fonctionner le service pour vous. Vous pouvez exporter votre établissement à tout moment. Lorsque vous fermez votre compte, nous supprimons vos données dans les meilleurs délais, sauf si la loi nous oblige à les conserver.',
        ],
      },
      {
        h: '8. Prix',
        blocks: [
          'Les abonnements payants sont facturés d’avance, au mois ou à l’année. Il n’y a pas de frais par réservation. Les prix s’entendent hors taxes, TVA en sus le cas échéant. Vous pouvez résilier à la fin de chaque période de facturation.',
        ],
      },
      {
        h: '9. Responsabilité',
        blocks: [
          'Nous sommes pleinement responsables des dommages que nous causons intentionnellement ou par négligence grave, ainsi que des atteintes à la vie, à l’intégrité physique ou à la santé. Pour le reste, nous ne sommes responsables qu’en cas de manquement à des obligations essentielles et uniquement pour les dommages typiques et prévisibles, dans la limite des montants que vous avez payés au cours des 12 mois précédant le dommage. Pendant l’accès anticipé gratuit, notre responsabilité est limitée dans toute la mesure permise par la loi.',
        ],
      },
      {
        h: '10. Modification des présentes conditions',
        blocks: ['Si nous modifions ces conditions, nous vous écrivons au moins 30 jours avant l’entrée en vigueur de la modification. Si vous n’êtes pas d’accord, vous pouvez fermer votre compte d’ici là.'],
      },
      {
        h: '11. Droit applicable et juridiction',
        blocks: [`Le droit estonien s’applique. La juridiction compétente est le tribunal du comté de Harju (Harju Maakohus) à Tallinn. Questions : ${c.support}`],
      },
    ],
  },
  dpa: {
    h1: 'Accord de traitement des données',
    updated: `Version du 10 décembre 2026 (${DPA_VERSION})${NOTE_FR}`,
    sections: [
      {
        blocks: [
          `Le présent accord au titre de l’art. 28 du RGPD est conclu entre l’établissement qui utilise ${B} (« vous », le responsable du traitement) et ${c.name}, ${c.street}, ${c.city}, Estonie, numéro d’immatriculation ${c.registry} (« nous », le sous-traitant). Il fait partie de nos conditions d’utilisation. Un administrateur de votre établissement l’accepte dans l’application sous Réglages → Protection des données ; nous enregistrons qui a accepté quelle version et quand. Il couvre toutes les données personnelles que nous traitons pour vous. En cas de contradiction avec les conditions d’utilisation, le présent accord prévaut.`,
        ],
      },
      {
        h: '1. Objet et durée',
        blocks: [
          `Nous traitons des données personnelles pour vous afin de fournir ${B} : le planning des réservations, le widget de réservation, les e-mails à vos clients et à votre équipe, les fiches clients, les exports, les sauvegardes et l’assistance. L’accord s’applique aussi longtemps que nous fournissons le service à votre établissement. Les obligations de confidentialité et de suppression perdurent tant que nous détenons vos données.`,
        ],
      },
      {
        h: '2. Nature et finalité',
        blocks: [
          'Nous stockons, organisons, affichons, recherchons, envoyons, exportons, sauvegardons et supprimons des données, uniquement pour faire fonctionner le service pour vous tel que vous l’avez configuré. Nous n’utilisons pas vos données à nos propres fins, ne les vendons pas et n’utilisons pas les données des clients ni les réservations pour entraîner des modèles d’IA.',
        ],
      },
      {
        h: '3. Données et personnes concernées',
        blocks: [
          {
            list: [
              'Vos clients : nom, adresse e-mail, numéros de téléphone, entreprise et adresse postale (si vos formulaires les demandent), langue, réservations (date, heure, formule, nombre de personnes, prix, acompte et statut de paiement), remarques et réponses aux champs personnalisés de votre formulaire de réservation, fichiers joints aux réservations, notes de votre équipe sur les clients, et les e-mails qui leur sont envoyés avec leur statut de remise.',
              'Votre équipe : nom, adresse e-mail, rôle, données de connexion, et le journal indiquant qui a modifié quelle réservation.',
              'Ce que les clients saisissent dans la recherche en texte libre (ce qu’ils cherchent). Les adresses e-mail et les numéros de téléphone en sont retirés avant le traitement.',
            ],
          },
          'Vous décidez de ce que demandent vos formulaires de réservation. Ne demandez pas de données de santé ni d’autres catégories particulières de données (art. 9 du RGPD), sauf si vous en avez besoin.',
        ],
      },
      {
        h: '4. Vos instructions',
        blocks: [
          'Nous traitons les données uniquement sur vos instructions documentées : le présent accord, les conditions d’utilisation, ce que vous configurez et faites dans l’application ou via l’API, et les demandes écrites des administrateurs de votre établissement. Nous ne suivons d’autres instructions que lorsque le droit de l’UE ou d’un État membre l’exige, et vous en informons au préalable sauf si ce droit l’interdit. Si nous estimons qu’une instruction enfreint le droit de la protection des données, nous vous en informons et pouvons attendre que vous la confirmiez ou la modifiiez.',
        ],
      },
      {
        h: '5. Confidentialité',
        blocks: [
          'Toute personne de notre entreprise ayant accès à vos données est tenue à la confidentialité. Notre personnel ne consulte les données clients d’un établissement que pour une assistance que vous avez demandée, pour assurer le fonctionnement et la sécurité du service, ou lorsque la loi l’exige. À chaque fois, il enregistre d’abord le motif ; vos administrateurs voient ce journal (qui, quand, pourquoi) dans l’application sous Réglages → Protection des données.',
        ],
      },
      {
        h: '6. Sécurité',
        blocks: [
          'Nous prenons les mesures techniques et organisationnelles de l’annexe 1 (art. 32 du RGPD) et les maintenons à jour. Nous pouvons les modifier tant que le niveau de protection ne diminue pas.',
        ],
      },
      {
        h: '7. Sous-traitants ultérieurs',
        blocks: [
          'Vous nous autorisez à recourir aux sous-traitants ultérieurs de l’annexe 2. Nous informons les administrateurs de votre établissement par e-mail au moins 30 jours avant d’en ajouter ou d’en remplacer un. Pendant ce délai, vous pouvez vous y opposer pour un motif important lié à la protection des données ; si nous ne pouvons pas résoudre le problème, vous pouvez mettre fin au contrat avant l’entrée en vigueur du changement.',
          'Nous imposons contractuellement à chaque sous-traitant ultérieur les mêmes obligations de protection des données que dans le présent accord et restons responsables envers vous de leur respect. Les données ne quittent l’UE/EEE qu’avec les garanties des art. 44 et suivants du RGPD : une décision d’adéquation (y compris le cadre de protection des données UE–États-Unis) ou les clauses contractuelles types de l’UE.',
        ],
      },
      {
        h: '8. Assistance',
        blocks: [
          'L’application vous permet de consulter, rectifier, exporter et effacer les données d’un client, afin que vous puissiez répondre aux demandes de vos clients. Si un client nous contacte directement, nous vous transmettons la demande dans les meilleurs délais et n’y répondons pas nous-mêmes. Nous vous aidons, avec les informations dont nous disposons, en matière de sécurité, de notification des violations, d’analyses d’impact relatives à la protection des données et de consultation de l’autorité (art. 32 à 36 du RGPD).',
        ],
      },
      {
        h: '9. Violations de données',
        blocks: [
          'Si une violation concerne vos données, nous en informons les administrateurs de votre établissement par e-mail dans les meilleurs délais, si possible dans les 48 heures après en avoir pris connaissance. Nous indiquons ce que nous savons : ce qui s’est passé, quels types de données et approximativement combien de personnes et d’enregistrements sont concernés, les conséquences probables et les mesures prises. Nous complétons ces informations au fur et à mesure.',
        ],
      },
      {
        h: '10. Restitution et suppression',
        blocks: [
          'Vous pouvez exporter à tout moment les données de votre établissement : réservations, clients et une sauvegarde complète. Lorsque le service pour votre établissement prend fin, nous supprimons ses données dans un délai de 30 jours, sauf si le droit de l’UE ou d’un État membre nous oblige à les conserver. Les copies dans les sauvegardes sont supprimées à l’expiration de ces sauvegardes, au plus tard 30 jours après. Sur demande, nous confirmons la suppression par écrit.',
        ],
      },
      {
        h: '11. Preuves et audits',
        blocks: [
          'Nous vous fournissons les informations nécessaires pour vérifier que nous respectons le présent accord et l’art. 28 du RGPD, et répondons à vos questions écrites. Vous-même, ou un auditeur tenu à la confidentialité, pouvez contrôler notre conformité moyennant un préavis d’au moins 30 jours, pendant les heures ouvrables et sans perturber l’activité, en principe au plus une fois par an, sauf en cas de violation ou à la demande d’une autorité. Chaque partie supporte ses propres frais.',
        ],
      },
      {
        h: '12. Dispositions finales',
        blocks: [
          'La responsabilité est régie par les conditions d’utilisation ; l’art. 82 du RGPD n’est pas affecté. Le droit estonien s’applique et la juridiction compétente est le tribunal du comté de Harju (Harju Maakohus) à Tallinn, comme dans les conditions. Si une disposition est invalide, les autres restent en vigueur. Si nous modifions le présent accord, nous vous écrivons au moins 30 jours avant ; les changements de sous-traitants ultérieurs suivent la section 7.',
        ],
      },
      {
        h: 'Annexe 1 : Mesures techniques et organisationnelles',
        blocks: [
          {
            list: [
              'Localisation : toutes les données sont stockées et traitées dans l’UE (France), sur des serveurs exploités par Scaleway SAS.',
              'Chiffrement : chaque connexion est chiffrée (TLS), y compris entre nos serveurs et la base de données.',
              'Séparation : chaque enregistrement appartient à un établissement, et chaque requête est vérifiée par rapport aux établissements auxquels appartient l’utilisateur. Les tables de la base de données ne peuvent être lues et écrites qu’avec la clé secrète du service.',
              'Contrôle d’accès : identifiants personnels, rôles par établissement attribués par vos administrateurs, clés API par établissement avec une portée limitée, enregistrées uniquement sous forme hachée et révocables à tout moment.',
              'Notre personnel : l’accès à la plateforme est limité à quelques administrateurs nommément désignés. L’ouverture des données d’un établissement nécessite un motif, est journalisée et dure deux heures ; les administrateurs de l’établissement peuvent consulter le journal.',
              'Minimisation des données : les coordonnées sont retirées des recherches en texte libre avant que le modèle d’IA ne les voie ; les liens de confirmation et les clés ne sont enregistrés que sous forme hachée ; les journaux de serveur sont conservés 30 jours au maximum.',
              'Intégrité : les modifications des réservations sont journalisées avec leur auteur et leur date.',
              'Disponibilité : chaque établissement est sauvegardé chaque nuit ; les sauvegardes sont conservées 30 jours et peuvent être restaurées par l’établissement.',
              'Protection contre les abus : limites de débit et vérification anti-robot sur les formulaires publics et la connexion.',
              `Incidents : signalements de sécurité à ${c.security} ; les violations de données sont traitées comme indiqué à la section 9.`,
              'Révision : nous révisons ces mesures lorsque le service évolue, et au moins une fois par an.',
            ],
          },
        ],
      },
      {
        h: 'Annexe 2 : Sous-traitants ultérieurs',
        blocks: [
          {
            list: [
              'Scaleway SAS, France : hébergement de nos serveurs, de la base de données (Eurobase, notre propre plateforme), du stockage de fichiers et des sauvegardes ; lorsque cette option est activée, l’exécution du modèle d’IA de la recherche en texte libre.',
              'Resend, Inc., États-Unis : envoi des e-mails à vos clients et à votre équipe (adresse du destinataire et contenu de l’e-mail). Clauses contractuelles types de l’UE. Nous prévoyons de passer à un prestataire d’e-mail européen avant le lancement public.',
              'Features & Labels, Inc. (fal.ai), États-Unis : le modèle d’IA de la recherche en texte libre du widget de réservation. Il reçoit le texte saisi par un client, sans les adresses e-mail ni les numéros de téléphone, ainsi que vos formules et vos horaires libres. Clauses contractuelles types de l’UE.',
            ],
          },
          'Acomptes : si vous demandez des acomptes, les clients paient sur votre propre compte Mollie. Mollie B.V. est votre prestataire de services de paiement en vertu de votre propre contrat avec Mollie, et non notre sous-traitant ultérieur.',
        ],
      },
    ],
  },
};

export const legal = { en, de, fr };
