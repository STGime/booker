"""Example CentralPlanner exports (contacts and bookings) for the
"switch from CentralPlanner" page and help guide.

The columns are those of CentralPlanner's own Excel exports, in their order
(as in internal/booking/import_test.go and bookimport_test.go). Every
person, company, email address and phone number is made up (example.com,
555 numbers). The bookings fit the pilot fixture (Schwarzlicht-Insel:
lanes 1-8, party tables, minigolf), around the help screenshots' day
2027-01-09, with a few rows that show what the import does with past,
cancelled, deleted and unfitting bookings.

Writes apps/site/static/switch/centralplanner-{kontakte,buchungen}-beispiel.xlsx
and apps/site/src/lib/switch-sample.json (the first rows, for the page).
Usage: python3 scripts/cp-demo-data.py [repo]"""
import json, sys
from pathlib import Path
from openpyxl import Workbook
from openpyxl.styles import Font

repo = Path(sys.argv[1] if len(sys.argv) > 1 else '.')
out = repo / 'apps/site/static/switch'
out.mkdir(parents=True, exist_ok=True)

CONTACT_HEAD = ['CentralPlanner Kontakt ID', 'Offizielle Anrede', 'Formelle Anrede', 'Informelle Anrede', 'Anrede', 'Titel',
                'Vorname', 'Nachname', 'Telefon', 'Telefon (alternativ)', 'E-Mail', 'Firmenname', 'Straße & Hausnummer', 'Postleitzahl',
                'Stadt', 'Land', 'Bemerkung', 'Geschlecht', 'Schlagworte', 'Newsletter', 'Anzahl der Buchungen', 'Erstellzeitpunkt', 'Letzte Reservierung']
BOOK_HEAD = ['ID', 'Datum', 'Uhrzeit', 'Anzahl Gäste', 'Dauer in Minuten', 'Raum', 'Tisch', 'Notiz', 'Geschlecht', 'Titel',
             'Vorname', 'Nachname', 'Firmenname', 'Telefon', 'Telefon (alternativ)', 'E-Mail', 'Straße & Hausnummer', 'Postleitzahl', 'Stadt', 'Land',
             'Bemerkung', 'Schlagworte', 'Newsletter', 'Anzahl der Buchungen', 'Letzte Reservierung', 'Reservierungsbestätigungen und Erinnerungen',
             'Tagesnotiz', 'Status', 'Webformular', 'Erstellzeitpunkt', 'gelöscht?']

# (anrede, titel, first, last, company, street, zip, city, note, gender, tags, newsletter)
PEOPLE = [
    ('Frau', '', 'Jana', 'Hoffmann', '', 'Lindenstraße 12', '10969', 'Berlin', 'Bucht gern Bahn 3', 'female', 'Stammkunde', 'Newsletter bestätigt'),
    ('Herr', '', 'Tobias', 'Richter', 'Kegelclub Alle Neune', 'Am Anger 4', '12524', 'Berlin', 'Liga dienstags', 'male', 'Kegelclub, Stammkunde', 'Kein Newsletter'),
    ('Frau', 'Dr.', 'Miriam', 'Albrecht', 'Praxis Albrecht', 'Kurfürstendamm 101', '10711', 'Berlin', 'Teamevent im Januar', 'female', 'Firma', 'Newsletter bestätigt'),
    ('Herr', '', 'Kevin', 'Neumann', '', 'Sonnenallee 77', '12045', 'Berlin', '', 'male', 'Geburtstag', 'Newsletter angefragt'),
    ('Frau', '', 'Sabine', 'Krause', '', 'Parkweg 3', '14167', 'Berlin', 'Kindergeburtstag Lea (8)', 'female', 'Geburtstag', 'Newsletter bestätigt'),
    ('Herr', '', 'Murat', 'Yilmaz', 'Yilmaz Logistik GmbH', 'Industriestraße 20', '12099', 'Berlin', 'Rechnung an Firma', 'male', 'Firma', 'Kein Newsletter'),
    ('Frau', '', 'Elena', 'Popescu', '', 'Gartenstraße 8', '13355', 'Berlin', '', 'female', 'Stammkunde', 'Newsletter bestätigt'),
    ('Herr', '', 'Jonas', 'Becker', '', 'Kastanienallee 51', '10119', 'Berlin', '', 'male', '', 'Kein Newsletter'),
    ('Frau', '', 'Lisa', 'Schmitt', 'Grundschule am Park', 'Schulweg 1', '14169', 'Berlin', 'Klassenfahrt 4b', 'female', 'Schule', 'Kein Newsletter'),
    ('Herr', '', 'Paul', 'Lehmann', '', 'Bergstraße 9', '12169', 'Berlin', '', 'male', 'Stammkunde', 'Newsletter bestätigt'),
    ('Frau', '', 'Hannah', 'Wolf', '', 'Seestraße 30', '13353', 'Berlin', 'Rollstuhl, bitte Bahn 1', 'female', 'Stammkunde', 'Newsletter abgemeldet'),
    ('Herr', '', 'Ali', 'Demir', '', 'Hermannstraße 140', '12051', 'Berlin', '', 'male', 'Geburtstag', 'Newsletter bestätigt'),
    ('Frau', '', 'Katrin', 'Vogel', 'Vogel & Partner', 'Friedrichstraße 60', '10117', 'Berlin', 'Weihnachtsfeier', 'female', 'Firma', 'Kein Newsletter'),
    ('Herr', '', 'Felix', 'Braun', '', 'Wiesenweg 2', '14163', 'Berlin', '', 'male', '', 'Newsletter bestätigt'),
    ('Frau', '', 'Nina', 'Zimmermann', '', 'Rosenstraße 5', '10178', 'Berlin', '', 'female', 'Stammkunde', 'Kein Newsletter'),
    ('Herr', '', 'Daniel', 'Hartmann', 'Hartmann Bau', 'Ringstraße 44', '12105', 'Berlin', '', 'male', 'Firma, Kegelclub', 'Kein Newsletter'),
    ('Frau', '', 'Laura', 'Schulze', '', 'Ahornweg 17', '14165', 'Berlin', 'Vegetarisch', 'female', 'Geburtstag', 'Newsletter bestätigt'),
    ('Herr', '', 'Moritz', 'Keller', '', 'Bahnhofstraße 3', '14129', 'Berlin', '', 'male', '', 'Kein Newsletter'),
    ('Frau', '', 'Sophie', 'Lange', '', 'Dorfstraße 22', '14532', 'Kleinmachnow', '', 'female', 'Stammkunde', 'Newsletter bestätigt'),
    ('Herr', '', 'Lukas', 'Frank', '', 'Uferweg 6', '14109', 'Berlin', '', 'male', 'Geburtstag', 'Kein Newsletter'),
]

contacts = []
for i, (anr, tit, fn, ln, comp, street, zip_, city, note, gender, tags, nl) in enumerate(PEOPLE, 1):
    email = f'{fn.lower()}.{ln.lower()}@example.com'.replace('ü', 'ue').replace('ö', 'oe').replace('ä', 'ae')
    if i == 8:
        email = 'jonas.becker@example'  # broken on purpose: left out, reported
    phone = f'+49 151 5550 {1000 + i * 7}'
    salut = {'Frau': 'Sehr geehrte Frau', 'Herr': 'Sehr geehrter Herr'}[anr] + f' {tit + " " if tit else ""}{ln}'
    contacts.append({
        'CentralPlanner Kontakt ID': str(810000 + i), 'Offizielle Anrede': salut, 'Formelle Anrede': f'{anr} {ln}',
        'Informelle Anrede': f'Hallo {fn}', 'Anrede': anr, 'Titel': tit, 'Vorname': fn, 'Nachname': ln, 'Telefon': phone,
        'Telefon (alternativ)': '', 'E-Mail': email, 'Firmenname': comp, 'Straße & Hausnummer': street, 'Postleitzahl': zip_,
        'Stadt': city, 'Land': 'Deutschland', 'Bemerkung': note, 'Geschlecht': gender, 'Schlagworte': tags, 'Newsletter': nl,
        'Anzahl der Buchungen': str(1 + i % 6), 'Erstellzeitpunkt': f'{(i % 27) + 1:02d}.0{(i % 9) + 1}.2025 10:{i:02d}',
        'Letzte Reservierung': '',
    })
# one contact without a name or company: skipped
contacts.append({**{h: '' for h in CONTACT_HEAD}, 'CentralPlanner Kontakt ID': '810099', 'Stadt': 'Berlin', 'Land': 'Deutschland'})

# bookings: (date, time, guests, minutes, area, table, note, person index, status, web form, deleted)
B = [
    # past: guest history
    ('14.11.2026', '18:00', 5, 120, 'Bowling', 'Bahn 3', '', 1, 'akzeptiert', 'ja', 'nein'),
    ('21.11.2026', '19:00', 8, 120, 'Bowling', 'Bahn 1, Bahn 2', 'Liga', 2, 'akzeptiert', 'nein', 'nein'),
    ('28.11.2026', '15:00', 9, 120, 'Partyraum', 'Tisch 1', 'Kindergeburtstag', 5, 'akzeptiert', 'ja', 'nein'),
    ('05.12.2026', '17:00', 4, 45, 'Minigolf', '', '', 7, 'akzeptiert', 'ja', 'nein'),
    ('12.12.2026', '20:00', 6, 60, 'Bowling', 'Bahn 5', '', 10, 'nicht erschienen', 'ja', 'nein'),
    # upcoming
    ('08.01.2027', '18:00', 6, 120, 'Bowling', 'Bahn 3', '', 1, 'akzeptiert', 'ja', 'nein'),
    ('08.01.2027', '19:00', 12, 120, 'Bowling', 'Bahn 5, Bahn 6', 'Teamevent, Rechnung an Firma', 3, 'akzeptiert', 'nein', 'nein'),
    ('08.01.2027', '17:30', 4, 45, 'Minigolf', '', '', 14, 'akzeptiert', 'ja', 'nein'),
    ('09.01.2027', '11:00', 4, 60, 'Bowling', 'Bahn 4', '', 7, 'akzeptiert', 'ja', 'nein'),
    ('09.01.2027', '12:00', 10, 120, 'Partyraum', 'Tisch 2', 'Kindergeburtstag Lea (8), vegetarisch', 5, 'akzeptiert', 'ja', 'nein'),
    ('09.01.2027', '13:00', 6, 45, 'Minigolf', '', '', 12, 'akzeptiert', 'ja', 'nein'),
    ('09.01.2027', '13:15', 5, 45, 'Minigolf', '', '', 17, 'akzeptiert', 'ja', 'nein'),
    ('09.01.2027', '14:00', 5, 60, 'Bowling', 'Bahn 6', '', 19, 'akzeptiert', 'ja', 'nein'),
    ('09.01.2027', '21:00', 8, 120, 'Bowling', 'Bahn 1, Bahn 2', '', 10, 'akzeptiert', 'nein', 'nein'),
    ('09.01.2027', '22:00', 4, 60, 'Bowling', 'Bahn 3', '', 15, 'angefragt', 'ja', 'nein'),
    ('10.01.2027', '15:00', 3, 45, 'Minigolf', '', '', 4, 'akzeptiert', 'ja', 'nein'),
    ('10.01.2027', '16:00', 6, 120, 'Partyraum', 'Tisch 1', 'Geburtstag', 18, 'akzeptiert', 'ja', 'nein'),
    ('10.01.2027', '17:00', 6, 60, 'Bowling', 'Bahn 5', '', 20, 'akzeptiert', 'ja', 'nein'),
    ('12.01.2027', '19:00', 8, 120, 'Bowling', 'Bahn 1, Bahn 2', 'Liga', 2, 'akzeptiert', 'nein', 'nein'),
    ('13.01.2027', '10:00', 24, 120, 'Bowling', 'Bahn 1, Bahn 2, Bahn 3, Bahn 4', 'Klasse 4b', 9, 'akzeptiert', 'nein', 'nein'),
    ('15.01.2027', '18:00', 4, 60, 'Bowling', 'Bahn 3', '', 13, 'storniert', 'ja', 'nein'),
    ('16.01.2027', '19:00', 16, 180, 'Bowling', 'Bahn 4, Bahn 5, Bahn 6', 'Firmenfeier', 16, 'akzeptiert', 'nein', 'nein'),
    ('16.01.2027', '20:00', 2, 60, 'Bowling', 'Bahn 2', '', 8, 'akzeptiert', 'ja', 'ja'),
]
bookings = []
for n, (d, t, g, mins, area, table, note, pi, status, web, deleted) in enumerate(B, 1):
    p = PEOPLE[pi - 1]
    c = contacts[pi - 1]
    bookings.append({
        'ID': str(36100000 + n * 17), 'Datum': d, 'Uhrzeit': t, 'Anzahl Gäste': str(g), 'Dauer in Minuten': str(mins), 'Raum': area,
        'Tisch': table, 'Notiz': note, 'Geschlecht': p[9], 'Titel': p[1], 'Vorname': p[2], 'Nachname': p[3], 'Firmenname': p[4],
        'Telefon': c['Telefon'], 'Telefon (alternativ)': '', 'E-Mail': c['E-Mail'], 'Straße & Hausnummer': p[5], 'Postleitzahl': p[6],
        'Stadt': p[7], 'Land': 'Deutschland', 'Bemerkung': p[8], 'Schlagworte': p[10], 'Newsletter': p[11],
        'Anzahl der Buchungen': c['Anzahl der Buchungen'], 'Letzte Reservierung': '', 'Reservierungsbestätigungen und Erinnerungen': 'ja',
        'Tagesnotiz': '', 'Status': status, 'Webformular': web, 'Erstellzeitpunkt': '01.12.2026 09:00', 'gelöscht?': deleted,
    })

def write(path, head, rows, sheet):
    wb = Workbook()
    ws = wb.active
    ws.title = sheet
    ws.append(head)
    for c in ws[1]:
        c.font = Font(bold=True)
    for r in rows:
        ws.append([r.get(h, '') for h in head])
    wb.save(path)

write(out / 'centralplanner-kontakte-beispiel.xlsx', CONTACT_HEAD, contacts, 'Kontakte')
write(out / 'centralplanner-buchungen-beispiel.xlsx', BOOK_HEAD, bookings, 'Reservierungen')

sample = {
    'contacts': {'head': CONTACT_HEAD, 'rows': [[r[h] for h in CONTACT_HEAD] for r in contacts[:5]], 'total': len(contacts)},
    'bookings': {'head': BOOK_HEAD, 'rows': [[r[h] for h in BOOK_HEAD] for r in bookings[5:10]], 'total': len(bookings)},
}
(repo / 'apps/site/src/lib/switch-sample.json').write_text(json.dumps(sample, ensure_ascii=False, indent=1) + '\n')
print(len(contacts), 'contacts,', len(bookings), 'bookings')
