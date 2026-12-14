"""A CentralPlanner API v1 integration, written from CentralPlanner's own
docs (api.centralplanner.net/api-docs), pointed at this API instead.
It builds a venue from scratch with dummy data, then reads, changes and
deletes like a real integration would. Prints a check per step."""
# Usage: python3 scripts/cp-sim.py http://localhost:8080 <admin API key of a throwaway venue>
# (it deletes the venue's areas first). Locally: STORE=memory SEED_FIXTURE=1 ADMIN_TOKEN=dev.
import json, random, sys, datetime as dt, urllib.request, urllib.error

BASE, KEY = sys.argv[1].rstrip('/'), sys.argv[2]
random.seed(7)
ok = fail = 0

def call(method, path, body=None):
    req = urllib.request.Request(BASE + path, method=method, data=json.dumps(body).encode() if body is not None else None,
                                 headers={'x-api-key': KEY, 'Content-Type': 'application/json', 'Accept': 'application/json'})
    try:
        with urllib.request.urlopen(req) as r:
            return r.status, json.loads(r.read() or b'null')
    except urllib.error.HTTPError as e:
        raw = e.read()
        try:
            return e.code, json.loads(raw)
        except Exception:
            return e.code, raw.decode()

def check(name, cond, detail=''):
    global ok, fail
    if cond:
        ok += 1
        print(f'  ok    {name}')
    else:
        fail += 1
        print(f'  FAIL  {name}  {str(detail)[:300]}')

print('== connection')
s, me = call('GET', '/api/check_connection'); check('check_connection', s == 200, me)
s, me = call('GET', '/api/me'); check('me has an account with a timezone', s == 200 and me['accounts'][0]['timezone'], me)

print('== start from an empty account: delete existing areas')
s, areas = call('GET', '/api/areas')
for a in areas:
    s, x = call('DELETE', f"/api/areas/{a['id']}")
    check(f"delete area {a['name']}", s == 200, x)
s, areas = call('GET', '/api/areas'); check('no areas left', s == 200 and areas == [], areas)
s, tables = call('GET', '/api/tables'); check('no tables left', s == 200 and tables == [], tables)

print('== areas and tables')
AREAS = [  # name, default_duration, color, tables (name, people)
    ('Bowling', 60, 'blue', [(f'Bahn {i}', 6) for i in range(1, 9)]),
    ('Billard', 60, 'green', [(f'Billard {i}', 4) for i in range(1, 5)]),
    ('Restaurant', 120, 'orange', [(f'Tisch {i}', p) for i, p in enumerate([2, 2, 4, 4, 4, 6, 6, 8, 8, 10], 1)]),
    ('Partyraum', 180, 'purple', [('Partyraum', 30)]),
]
area_id, table_ids = {}, {}
for pos, (name, dur, color, ts) in enumerate(AREAS, 1):
    s, a = call('POST', '/api/areas', {'area': {'name': name, 'position': pos, 'default_duration': dur, 'color': color, 'online_status': True}})
    check(f'create area {name}', s == 201 and a['name'] == name and a['default_duration'] == dur, a)
    area_id[name] = a['id']
    table_ids[name] = []
    for tpos, (tn, people) in enumerate(ts, 1):
        s, t = call('POST', '/api/tables', {'table': {'area_id': a['id'], 'name': tn, 'people_count': people, 'position': tpos, 'online_status': True}})
        if s != 201:
            check(f'create table {tn}', False, t)
            continue
        table_ids[name].append((t['id'], people))
    check(f'{len(ts)} tables in {name}', len(table_ids[name]) == len(ts))
s, areas = call('GET', '/api/areas?includes=tables')
check('areas listed with their tables', s == 200 and len(areas) == 4 and sum(len(a['tables']) for a in areas) == 23, areas)
s, x = call('POST', '/api/areas', {'area': {'name': '', 'default_duration': 50}}); check('invalid area: 422 field errors', s == 422 and 'name' in x and 'default_duration' in x, x)

print('== tags and contacts')
for tag in ['Stammgast', 'Firma', 'Geburtstag', 'VIP', 'Kegelclub']:
    s, t = call('POST', '/api/tags', {'tag': {'name': tag}}); check(f'create tag {tag}', s == 201 and t['tag']['name'] == tag, t)
FIRST = ['Anna', 'Ben', 'Clara', 'David', 'Emma', 'Felix', 'Greta', 'Hannes', 'Ida', 'Jonas', 'Klara', 'Lukas', 'Mia', 'Noah', 'Olivia',
         'Paul', 'Quentin', 'Rosa', 'Simon', 'Tilda', 'Uwe', 'Vera', 'Willi', 'Xenia', 'Yusuf', 'Zoe', 'Erika', 'Fritz', 'Helga', 'Jürgen']
LAST = ['Müller', 'Schmidt', 'Schneider', 'Fischer', 'Weber', 'Meyer', 'Wagner', 'Becker', 'Schulz', 'Hoffmann', 'Koch', 'Richter',
        'Klein', 'Wolf', 'Schröder', 'Neumann', 'Schwarz', 'Zimmermann', 'Braun', 'Krüger', 'Hofmann', 'Hartmann', 'Lange', 'Schmitt',
        'Werner', 'Krause', 'Meier', 'Lehmann', 'Schmid', 'Schulze']
contacts = []
for i, (f, l) in enumerate(zip(FIRST, LAST)):
    c = {'title': random.choice(['Herr', 'Frau', None]), 'first': f, 'last': l, 'mail': f'{f.lower()}.{l.lower()}@example.com'.replace('ü', 'ue').replace('ö', 'oe'),
         'phone': f'+49 30 {4000000 + i * 137}', 'city': 'Berlin', 'zip': '10' + str(115 + i), 'street': f'Teststraße {i + 1}',
         'note': random.choice(['', 'Rollstuhl', 'Mag Bahn 8', '']), 'newsletter': 'subscribed' if i % 3 == 0 else 'not_subscribed'}
    if i % 7 == 0:
        c['company'] = f'{l} GmbH'
    s, x = call('POST', '/api/contacts', {'contact': c})
    if s != 201:
        check(f'create contact {f} {l}', False, x)
        continue
    contacts.append(x['contact'])
check('30 contacts created', len(contacts) == 30, len(contacts))
s, cnt = call('GET', '/api/contacts/count'); check('contacts/count = 30', s == 200 and cnt['total_entries'] == 30, cnt)
s, page = call('GET', '/api/contacts?perpage=10&page=3'); check('contacts paging (page 3 of 10)', s == 200 and len(page) == 10, len(page) if isinstance(page, list) else page)
s, x = call('GET', '/api/contacts/search?last=Weber&first=Emma'); check('search last+first', s == 200 and len(x) == 1 and x[0]['contact']['mail'].startswith('emma.weber'), x)
s, x = call('GET', '/api/contacts/search?phone=030%204000137'); check('search national phone number', s == 200 and len(x) == 1, x)
s, x = call('GET', '/api/contacts?only_with_newsletter=true'); check('10 newsletter subscribers', s == 200 and len(x) == 10, len(x) if isinstance(x, list) else x)
s, x = call('POST', '/api/contacts', {'contact': {'first': 'Anna', 'last': 'Müller', 'mail': contacts[0]['mail']}}); check('duplicate mail: 422 with contact_id', s == 422 and x.get('contact_id') == contacts[0]['id'], x)
s, x = call('POST', '/api/contacts', {'contact': {'mail': 'nobody@example.com'}}); check('no name: 422 {last: [...]}', s == 422 and 'last' in x, x)

# tag contacts (CentralPlanner tags contacts in its UI; here with tags on the contact)
s, tags = call('GET', '/api/tags'); tag_id = {t['tag']['name']: t['tag']['id'] for t in tags}
for i, c in enumerate(contacts[:12]):
    names = ['Stammgast'] + (['Firma'] if c.get('company') else []) + (['Kegelclub'] if i < 4 else [])
    s, x = call('PUT', f"/api/contacts/{c['id']}", {'contact': {'tags': names}}); 
    if s != 200 or sorted(x['contact']['tags']) != sorted(names):
        check(f"tag {c['last']}", False, x)
check('12 contacts tagged', True)

print('== bookings')
today = dt.date(2026, 12, 15)
def day(n):
    d = today + dt.timedelta(days=n)
    return d if d.isoformat() not in ('2026-12-24', '2026-12-31') else d + dt.timedelta(days=1)
made, refused = [], []
for n in range(70):
    area = random.choice(['Bowling', 'Bowling', 'Billard', 'Restaurant', 'Restaurant', 'Partyraum'])
    c = random.choice(contacts)
    d = day(random.randrange(0, 14))
    guests = {'Bowling': random.randint(2, 12), 'Billard': random.randint(2, 4), 'Restaurant': random.randint(2, 8), 'Partyraum': random.randint(10, 30)}[area]
    body = {'type': 'SingleBooking', 'contact_id': c['id'], 'area_id': area_id[area], 'date': d.isoformat(), 'hour': random.randint(14, 19),
            'minute': random.choice([0, 0, 30]) if area != 'Bowling' else 0, 'number_guests': guests, 'note': random.choice([None, 'Kindergeburtstag', 'Firmenfeier', '']),
            'send_confirmation': False}
    if area == 'Bowling' and guests <= 6 and random.random() < .5:
        body['table_ids'] = [random.choice(table_ids['Bowling'])[0]]
    s, b = call('POST', '/api/bookings', body)
    if s == 201:
        made.append(b)
    elif s == 422:
        refused.append((body, b))
    else:
        check('booking', False, (s, b))
check(f'{len(made)} single bookings made, {len(refused)} refused as full (422)', len(made) >= 50 and all('error' in r[1] for r in refused), refused[:2])
for b in made:
    if b['contact_id'] not in {c['id'] for c in contacts}:
        check('booking keeps contact_id', False, b); break
else:
    check('every booking carries its contact_id', True)
pinned = [b for b in made]
s, x = call('POST', '/api/bookings', {'type': 'SingleBooking', 'contact_id': contacts[0]['id'], 'area_id': area_id['Bowling'], 'date': '2026-12-24', 'hour': 15, 'minute': 0, 'number_guests': 4})
check('closed day (24.12.): 422', s == 422, x)

# a bowling club every Tuesday until March, and a monthly round on the 2nd Thursday
s, rec = call('POST', '/api/bookings', {'type': 'RecurringBooking', 'contact_id': contacts[1]['id'], 'area_id': area_id['Bowling'], 'date': '2027-01-05',
                                         'hour': 19, 'minute': 0, 'number_guests': 10, 'duration': 120, 'recurring_spacing': 'w-1', 'recurring_last_date': '2027-03-30'})
check('weekly Kegelclub (w-1) booked', s == 201 and rec['group_id'] and rec['type'] == 'RecurringBooking', rec)
s, rec2 = call('POST', '/api/bookings', {'type': 'RecurringBooking', 'contact_id': contacts[2]['id'], 'area_id': area_id['Restaurant'], 'date': '2027-01-14',
                                          'hour': 18, 'minute': 30, 'number_guests': 6, 'recurring_spacing': 'e-1', 'recurring_last_date': '2027-06-30'})
check('monthly 2nd Thursday (e-1) booked', s == 201 and rec2['group_id'], rec2)
s, x = call('GET', '/api/bookings?date=2027-02-16'); check('Kegelclub on 16.02.2027', s == 200 and any(b['group_id'] == rec['group_id'] for b in x), x)
s, x = call('GET', '/api/bookings?date=2027-03-11'); check('monthly round on 11.03.2027 (2nd Thursday)', s == 200 and any(b['group_id'] == rec2['group_id'] for b in x), x)

print('== reading bookings')
d0 = made[0]['date']
s, x = call('GET', f'/api/bookings?date={d0}&includes=all'); check(f'bookings of {d0} with contact, area, tables', s == 200 and x and all('contact' in b and 'area' in b and 'tables' in b for b in x), x[:1])
s, c1 = call('GET', f'/api/bookings/count?date={d0}'); check('bookings/count matches the list', s == 200 and c1['total_entries'] == len(x), (c1, len(x)))
s, x = call('GET', '/api/bookings?order=created_at-desc&perpage=5'); check('order + perpage', s == 200 and len(x) == 5, x)
s, one = call('GET', f"/api/bookings/{made[0]['id']}?includes=tables"); check('one booking with its tables', s == 200 and one['tables'], one)

print('== availability and a webform reservation')
s, av = call('GET', f"/api/availabilities?people_count=4&date_from=2026-12-15&date_to=2026-12-21&area_id={area_id['Billard']}")
check('availabilities for a week', s == 200 and len(av['days']) == 7 and any(d['slots'] for d in av['days']), av)
slot = next(sl for d in av['days'] for sl in d['slots'])
s, r = call('POST', '/api/reservations', {'reservation': {'start': slot['start'], 'area_id': slot['area_id'], 'people_count': 4, 'note': 'Über die Website',
              'newsletter_opt_in': False, 'skip_confirmation_mail': True, 'contact': {'first': 'Neu', 'last': 'Kunde', 'mail': 'neu.kunde@example.com', 'phone': '+49 30 9999999'}}})
check('reservation from a free slot', s == 201 and r['webform'] is True and r['status'] in ('auto_accepted', 'open'), r)

print('== changes')
b = made[3]
s, x = call('PUT', f"/api/bookings/{b['id']}", {'hour': 20, 'minute': 0, 'note': 'Verschoben', 'send_confirmation': False})
check('move a booking to 20:00', s == 200 and x['hour'] == 20 and x['note'] == 'Verschoben', x)
if s != 200:  # 20:00 may be taken: try 21:00
    s, x = call('PUT', f"/api/bookings/{b['id']}", {'hour': 21, 'minute': 0}); check('… or to 21:00', s == 200, x)
s, x = call('PUT', f"/api/bookings/{b['id']}", {'contact_id': contacts[5]['id']}); check('booking moved to another contact', s == 200 and x['contact_id'] == contacts[5]['id'], x)
s, x = call('PUT', f"/api/bookings/{b['id']}", {'area_id': area_id['Partyraum']}); check('area change refused (422)', s == 422, x)
s, x = call('DELETE', f"/api/bookings/{made[4]['id']}"); check('cancel a booking', s == 200 and x['status'] == 'declined', x)
s, x = call('PUT', f"/api/contacts/{contacts[6]['id']}", {'contact': {'phone2': '+49 170 1234567', 'city': 'Potsdam', 'newsletter': 'unsubscribed'}})
check('contact changed (other fields kept)', s == 200 and x['contact']['city'] == 'Potsdam' and x['contact']['last'] == contacts[6]['last'] and x['contact']['newsletter'] == 'unsubscribed', x)
s, x = call('PUT', f"/api/tags/{tag_id['Stammgast']}", {'tag': {'name': 'Stammkunde'}}); check('rename a tag', s == 200 and x['tag']['name'] == 'Stammkunde', x)
s, x = call('GET', f"/api/contacts/{contacts[0]['id']}"); check('renamed on the contacts', s == 200 and 'Stammkunde' in x['contact']['tags'], x)
s, x = call('DELETE', f"/api/tags/{tag_id['VIP']}"); check('delete an unused tag', s == 200, x)
s, x = call('PUT', f"/api/areas/{area_id['Restaurant']}", {'area': {'name': 'Restaurant & Bar', 'default_duration': 90}}); check('rename area, new default duration', s == 200 and x['name'] == 'Restaurant & Bar' and x['default_duration'] == 90, x)
t9 = table_ids['Restaurant'][9][0]
s, x = call('PUT', f'/api/tables/{t9}', {'table': {'people_count': 12, 'name': 'Tisch 10 (groß)'}}); check('table enlarged and renamed', s == 200 and x['people_count'] == 12, x)
busy = next((t for t, _ in table_ids['Bowling'] if any(t in [tb['id'] for tb in call('GET', f"/api/bookings/{b['id']}?includes=tables")[1].get('tables', [])] for b in made[:15])), None)
if busy:
    s, x = call('DELETE', f'/api/tables/{busy}'); check('table with future bookings can\'t be deleted (422)', s == 422, x)
free = None
s, x = call('POST', '/api/tables', {'table': {'area_id': area_id['Billard'], 'name': 'Billard 5', 'people_count': 4}})
s2, y = call('DELETE', f"/api/tables/{x['id']}"); check('new unused table deleted', s == 201 and s2 == 200, (x, y))
s, x = call('DELETE', f"/api/contacts/{contacts[29]['id']}")
check('delete a contact (refused while they have upcoming bookings, else erased)', s in (200, 422), x)
s, x = call('POST', '/api/bookings', {'area_id': area_id['Bowling']}); check('missing fields: 422 per field', s == 422 and {'contact_id', 'date', 'number_guests'} <= set(x), x)

print(f'\n{ok} ok, {fail} failed')
sys.exit(1 if fail else 0)
