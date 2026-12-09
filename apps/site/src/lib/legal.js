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
    updated: 'Last updated: 9 December 2026',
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
          `If you send us a question with “Ask us!”, we store it with your email address, the part of the app you were in and your language, to answer you (Art. 6(1)(b) GDPR). Questions are deleted after one year, or earlier if you ask us at ${c.dpo}.`,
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
              'Mistral AI models run by Scaleway SAS (France): the free-text search in the booking widget. They receive the text a guest types and the venue’s offers.',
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
          'All data is stored in the EU (France). The only provider outside the EU is Resend (USA), for sending emails. Transfers rely on the EU standard contractual clauses and, where the provider is certified, the EU-US Data Privacy Framework.',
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
    updated: 'Stand: 9. Dezember 2026',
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
          `Wenn Sie uns mit „Fragt uns!“ eine Frage schicken, speichern wir sie mit Ihrer E-Mail-Adresse, dem Bereich der App, in dem Sie waren, und Ihrer Sprache, um Ihnen zu antworten (Art. 6 Abs. 1 lit. b DSGVO). Fragen löschen wir nach einem Jahr, oder früher, wenn Sie uns an ${c.dpo} darum bitten.`,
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
              'Modelle von Mistral AI, betrieben von Scaleway SAS (Frankreich): die Freitextsuche im Buchungs-Widget. Sie erhalten den Text, den ein Gast eintippt, und die Angebote des Betriebs.',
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
          'Alle Daten werden in der EU (Frankreich) gespeichert. Der einzige Dienstleister außerhalb der EU ist Resend (USA) für den E-Mail-Versand. Die Übermittlung stützt sich auf die EU-Standardvertragsklauseln und, wo der Anbieter zertifiziert ist, auf das EU-US Data Privacy Framework.',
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
};

export const legal = { en, de };
