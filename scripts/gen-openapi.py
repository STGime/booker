#!/usr/bin/env python3
"""Writes internal/httpapi/openapi.json (served at GET /v1/openapi.json).

Edit this file, run `python3 scripts/gen-openapi.py`, commit both. A Go test
checks that every route of the API is in the spec and the other way round.
The product name is not written here: the server fills info.title from
packages/brand at runtime.
"""
import json, os

def ref(n): return {"$ref": f"#/components/schemas/{n}"}
def arr(x): return {"type": "array", "items": x}
S = {"type": "string"}; I = {"type": "integer"}; B = {"type": "boolean"}
ROLE = {"type": "string", "enum": ["view", "book", "admin"], "description": "access level: view sees the day plan and bookings; book also books, changes and cancels and does the day's work (blocks, guests, attachments, emails); admin also settings, team, API keys, backups and GDPR. The older names still work: owner = admin, staff = book, and for keys read = view, write = book"}
DT = {"type": "string", "format": "date-time"}
DATE = {"type": "string", "format": "date", "example": "2026-12-05"}
CENTS = {"type": "integer", "description": "amount in euro cents"}
I18N = {"type": "object", "additionalProperties": S, "example": {"en": "Bowling lane", "de": "Bowlingbahn"}}

def obj(props, req=None, desc=None):
    o = {"type": "object", "properties": props}
    if req: o["required"] = req
    if desc: o["description"] = desc
    return o

ERROR_CODES = ["plan_required", "dpa_required", "unconfirmed_account", "too_soon", "unauthorized", "rate_limited", "not_found", "unknown_offer", "unavailable", "in_past", "invalid_guests", "invalid_duration",
               "invalid_date", "invalid_selection", "invalid_seating", "invalid_fields", "invalid_request", "invalid_config", "config_conflict", "block_overlap", "forbidden",
               "wrong_state", "busy", "too_late", "not_online", "future_bookings", "transfers_outstanding", "file_type", "invalid_backup", "last_owner", "too_many_venues", "guest_exists", "not_contact_export", "not_booking_export", "payment_required", "venue_paused", "billing_offline", "invalid_vat_id", "announcement", "too_many_threads", "access_reason_required", "no_account", "too_large", "not_an_image", "image_size", "too_many_images", "demo", "unauthorized", "account_suspended", "email_not_confirmed", "internal"]
HEX = {**S, "pattern": "^#[0-9a-fA-F]{6}$"}
PICTURE = {**S, "pattern": "^[0-9a-f]{20}\\.(jpg|png)$", "description": "an uploaded picture (POST /v1/admin/venues/{venue}/pictures); shown from GET /v1/venues/{venue}/pictures/{pic}"}
SLOTS = obj({"slots": arr({"$ref": "#/components/schemas/Slot"})})

schemas = {
    "Error": obj({"error": {**S, "enum": ERROR_CODES, "description": "machine-readable code (translate this, not the message)"},
                  "message": S, "details": {"type": "object", "description": "unavailable: {alternatives: Slot[]}; block_overlap: {conflicts}; "
                                                                             "config_conflict: {orphans}; invalid_config: {code, args}"}}, ["error"]),
    "Selection": obj({"categories": {"type": "object", "additionalProperties": I, "description": "guests per price category (must add up to guests)"},
                      "addOns": {"type": "object", "additionalProperties": I, "description": "quantity per add-on"}}),
    "Line": obj({"kind": {**S, "enum": ["person", "category", "unit", "booking", "addon"]}, "id": S, "name": I18N, "quantity": I, "unit": CENTS, "amount": CENTS}),
    "Quote": obj({"lines": arr(ref("Line")), "total": CENTS, "deposit": CENTS, "selection": ref("Selection")}),
    "OnlineOff": {**obj({"until": {**S, "format": "date", "description": "last day it is off (venue time); empty = until switched on again"},
                         "note": {**S, "maxLength": 200, "description": "why, for the team"}}),
                  "description": "not bookable online (the team can still book it); not shown to guests"},
    "Theme": obj({"mode": {**S, "enum": ["light", "dark"]}, "primary": HEX, "onPrimary": HEX, "background": HEX,
                  "text": HEX, "surface": HEX, "line": HEX, "radius": {"type": "integer", "minimum": 0, "maximum": 24},
                  "font": {**S, "enum": ["system", "inherit", "serif", "rounded", "mono"]}, "logo": PICTURE,
                  "texts": {"type": "object", "description": "the venue's own widget texts per language (empty = the widget's default); keys and maximum lengths: title 60, chooseOffer 120, book 40, note 300, doneTitle 80, thanks 300; no < or >",
                      "properties": {k: I18N for k in ["title", "chooseOffer", "book", "note", "doneTitle", "thanks"]}, "additionalProperties": False}}),
    "Offer": obj({"id": S, "name": I18N, "description": I18N, "picture": PICTURE,
                  "requirements": arr(obj({"typeId": S, "count": {"type": "object", "description": "fixed count ({fixed}), one per n guests ({perGuests, max}) or tables by seats ({bySeats: true}: the fewest free tables, preferably neighbours, whose seats fit the group)"},
                                           "offset": {**I, "description": "minutes after the booking start"}, "duration": {**I, "description": "0 = the booking's duration"},
                                           "alternatives": {**arr(S), "maxItems": 5, "description": "other resource types that can serve this part (same start grid, unit and kind); guests may choose with seating"}})),
                  "durations": arr(I), "minGuests": I, "maxGuests": I, "leadTime": {**I, "description": "minutes"}, "requestOnly": B, "onlineOff": {**ref("OnlineOff"), "description": "the whole offer is off online (open-ended: hidden from guests; until a date: bookable after it). Staff can still book it"},
                  "price": obj({"perPerson": CENTS, "perBooking": CENTS,
                                "perUnit": {**CENTS, "description": "per booked resource of unitType, e.g. per lane"},
                                "unitType": {**S, "description": "exclusive resource type the offer books"}, "perHour": B, "deposit": CENTS,
                                "transfer": {**B, "description": "guests may also pay the deposit by bank transfer (needs the venue's transfer account)"},
                                "categories": arr(obj({"id": S, "name": I18N, "perPerson": CENTS}))}),
                  "addOns": arr(obj({"id": S, "name": I18N, "price": CENTS, "perPerson": B, "max": I})),
                  "policy": obj({"changeUntil": I, "cancelUntil": I, "refundUntil": I, "noRefund": B, "noChange": B, "noCancel": B,
                                 "fixed": arr({"type": "string", "enum": ["time", "duration", "guests"]})},
                  desc="minutes before the start until which guests may change / cancel / get the deposit back")}),
    "Field": obj({"id": {**S, "pattern": "^[a-z0-9][a-z0-9_-]{0,39}$"}, "for": {**S, "enum": ["booking", "guest"]},
                  "type": {**S, "enum": ["text", "number", "date", "choice", "check"]}, "name": I18N,
                  "options": {**arr(obj({"id": S, "name": I18N})), "description": "choice fields: the answers (at most 20)"},
                  "online": {**B, "description": "booking fields: asked in the widget"},
                  "required": {**B, "description": "online booking fields: guests must answer it"}},
                 ["id", "for", "type", "name"], desc="a venue's own field on bookings or guests (at most 30)"),
    "FieldValues": {"type": "object", "additionalProperties": {**S, "maxLength": 500},
                    "description": "field id → value: text, a number (\"8\"), a date (YYYY-MM-DD), an option id, or \"yes\" for check fields; empty values are left out"},
    "Venue": obj({"id": S, "name": S, "timeZone": {**S, "example": "Europe/Berlin"}, "defaultLang": {**S, "enum": ["en", "de"]},
                  "fields": {**arr(ref("Field")), "description": "config: all fields; public venue: only the booking fields asked online"},
                  "timeFormat": {**S, "enum": ["24h", "12h"]}, "offers": arr(ref("Offer")), "resourceTypes": arr(obj({"id": S, "name": I18N, "pool": B, "rule": {"type": "object"},
                                            "combos": {**arr(arr(S)), "description": "groups of resource ids that may be pushed together (2-12 each); units booked by capacity combine only within one group. Without: any units, neighbours in list order preferred"},
                                            "onlineOff": ref("OnlineOff"), "color": {**S, "description": "#rrggbb: the type's colour in the day plan"}})), "theme": ref("Theme"),
                  "transfer": obj({"holder": S, "iban": S, "bic": S, "bank": S, "payWithinDays": {**I, "description": "the transfer is due at the end of the venue's day this many days after booking (1-60)"},
                                   "remindAfterDays": {**I, "description": "reminder email this many days after booking; 0 = none"},
                                   "onMissed": {**S, "enum": ["", "cancel"], "description": "cancel: cancel bookings whose transfer is overdue and email the guest"}},
                                  desc="bank account for deposits paid by transfer (config only)"),
                  "emails": ref("EmailSettings"), "contact": ref("Contact"),
                  "assistantOff": {**B, "description": "hide the free-text search in the widget"},
                  "newsletter": {"description": "config: {on, text} (the widget offers the newsletter; text = consent text by language, empty = default, at most 500 characters). Public venue: the consent text by language, only when offered",
                                 "oneOf": [obj({"on": B, "text": I18N}), I18N]},
                  "industry": {**S, "enum": ["bowling", "party", "restaurant", "other"]},
                  "description": {**I18N, "description": "one line about the venue for guests (max 300 characters per language)"},
                  "maxGuestsAtOnce": {**I, "description": "optional limit of guests in the venue at the same time; 0 = none. Only warns staff (Day.over), never refuses a booking"},
                  "resources": arr(obj({"id": S, "typeId": S, "name": S, "capacity": I, "sort": I,
                                        "seats": {**I, "description": "capacity in people of a unit booked one by one (e.g. the seats at a table, players on a paintball field); needed when an offer takes this type by capacity (count.bySeats). Shared (pool) types use capacity instead"},
                                        "onlineOff": ref("OnlineOff")}))}),
    "Contact": obj({"street": S, "zip": S, "city": S, "country": S, "phone": S, "email": {**S, "format": "email"}, "website": S},
                   desc="the venue's address and contact details (emails, calendar invitations)"),
    "Slot": obj({"start": DT, "end": DT, "price": CENTS, "deposit": CENTS}, desc="a bookable start; only times that can really be booked are returned"),
    "CheckSlot": obj({"start": DT, "end": DT, "price": CENTS, "deposit": CENTS, "resources": arr(S)}, desc="a possible booking: when, and the resources (lane, table…) it would take"),
    "GuestBookingRequest": {"allOf": [{"$ref": "#/components/schemas/BookingRequest"}, obj({"email": {**S, "format": "email"}}, ["email"])],
                            "description": "a guest booking needs a valid email; resources are ignored"},
    "BookingRequest": obj({"offer": S, "guests": I, "date": {**DATE, "description": "business date (a 00:30 start can belong to the day before)"},
                           "duration": {**I, "description": "minutes"}, "start": DT, "name": S, "email": S, "phone": S, "notes": S,
                           "lang": {**S, "enum": ["en", "de"]}, "selection": ref("Selection"),
                           "seating": {**S, "description": "resource type chosen among the offer's alternatives; empty = no preference"},
                           "fields": {**ref("FieldValues"), "description": "answers to the venue's booking fields (online: only those asked online; required ones needed)"},
                           "newsletter": {**B, "description": "online only, when the venue offers it: the guest ticked the newsletter box; they get an email to confirm (double opt-in)"},
                           "resources": {**arr(S), "description": "staff only: these resources are booked (even more than needed)"}},
                          ["offer", "guests", "date", "duration", "start", "name"]),
    "GuestBooking": obj({"id": S, "venueId": S, "offerId": S, "status": {**S, "enum": ["confirmed", "pending_payment", "requested", "cancelled"]},
                         "guests": I, "date": DATE, "start": DT, "end": DT, "duration": I, "name": S, "email": S, "lang": S, "price": CENTS, "deposit": CENTS,
                         "lines": arr(ref("Line")), "selection": ref("Selection"), "holdExpires": DT, "refundDue": CENTS,
                         "changeDeadline": {**DT, "description": "absent when guests can't change online"}, "cancelDeadline": {**DT, "description": "absent when guests can't cancel online"},
                         "fixed": arr({"type": "string", "enum": ["time", "duration", "guests"]}),
                         "transfer": obj({"holder": S, "iban": S, "bic": S, "bank": S, "amount": CENTS, "due": DT, "reference": {**S, "description": "what the guest writes on the transfer"}, "chosen": B},
                                         desc="the bank transfer the guest can choose (or chose) for the deposit; absent when not offered"),
                         "manageToken": {**S, "description": "only in the response to creating the booking; keep it secret"}}),
    "ChangeRequest": obj({"start": DT, "date": DATE, "duration": I, "guests": I, "selection": ref("Selection"),
                          "resources": {**arr(S), "description": "staff only"}}, desc="fields left out keep their value"),
    "Booking": obj({"id": S, "venue_id": S, "offer_id": S, "status": {**S, "enum": ["confirmed", "pending_payment", "requested", "cancelled"]},
                    "channel": {**S, "enum": ["online", "staff"]}, "guests": I, "date": DATE, "start_at": DT, "end_at": DT,
                    "duration": I, "name": S, "email": S, "phone": S, "notes": S, "lang": S, "price": CENTS, "deposit": CENTS, "refund_due": CENTS,
                    "stage": {**S, "enum": ["", "no_show", "declined"], "description": "no_show on a confirmed booking nobody came to, declined on a cancelled request"},
                    "lines": arr({"$ref": "#/components/schemas/Line"}), "selection": {"$ref": "#/components/schemas/Selection"},
                    "hold_expires_at": {"type": ["string", "null"], "format": "date-time"},
                    "payment_id": S, "pay_method": {**S, "enum": ["", "transfer"]}, "transfer_due_at": DT, "transfer_reminded_at": DT, "series_id": S, "series_no": I, "guest_key": S, "created_at": DT,
                    "seating": S, "fields": ref("FieldValues")},
                   desc="staff view of a booking (the guest's manage token is never included)"),
    "Block": obj({"id": S, "venue_id": S, "resource_ids": arr(S), "start_at": DT, "end_at": DT, "reason": S, "created_at": DT}),
    "Allocation": obj({"id": S, "venue_id": S, "booking_id": S, "block_id": S, "resource_id": S, "start_at": DT, "end_at": DT, "units": I,
                       "expires_at": {"type": ["string", "null"], "format": "date-time"}, "created_at": DT}),
    "Day": obj({"date": DATE, "venue": {"type": "object", "description": "the venue configuration"},
                "bookings": arr({"$ref": "#/components/schemas/Booking"}), "blocks": arr({"$ref": "#/components/schemas/Block"}),
                "allocations": arr({"$ref": "#/components/schemas/Allocation"}),
                "over": arr(obj({"start": DT, "end": DT, "guests": {**I, "description": "peak number of guests"}},
                                desc="a stretch in which the day's bookings go over the venue's maxGuestsAtOnce (warning only)"))}),
    "BlockRequest": obj({"resource_ids": arr(S), "start": DT, "end": DT, "reason": S,
                         "force": {**B, "description": "create it even if bookings overlap (otherwise 409 block_overlap)"}}, ["resource_ids", "start", "end"]),
    "SeriesRequest": {"allOf": [ref("BookingRequest"), obj({
        "repeat": {**S, "enum": ["daily", "weekly", "monthly", "monthly_nth", "monthly_last"], "default": "weekly",
                   "description": "monthly: same day of the month; monthly_nth: e.g. the 2nd Tuesday; monthly_last: e.g. the last Friday (taken from the first date). Months without that day are skipped."},
        "every": {**I, "minimum": 1, "maximum": 30, "description": "required: every N days (≤30), weeks (≤8) or months (≤12)"},
        "everyWeeks": {**I, "minimum": 1, "maximum": 8, "description": "older name of every for weekly series"},
        "count": {**I, "minimum": 2, "maximum": 52, "description": "number of dates (all within two years); exactly one of count and until"},
        "until": {**DATE, "description": "last possible date (within two years, at most 52 dates); exactly one of count and until. The first date must fit the pattern (e.g. be a last Friday for monthly_last)."},
        "dryRun": {**B, "description": "only report which dates are free"},
        "seriesId": {**S, "description": "optional, makes retries safe"}})]},
    "SeriesResult": obj({"seriesId": S, "ok": I, "failed": I, "occurrences": arr(obj({"date": DATE, "start": DT, "bookingId": S, "error": S, "message": S}))}),
    "Membership": obj({"id": S, "venue_id": S, "user_id": S, "email": S, "role": ROLE, "created_at": DT}),
    "MyVenue": obj({"id": S, "name": S, "role": ROLE, "plan": {**S, "enum": ["trial", "paid"]},
                    "trialEnds": {**DT, "description": "end of the test period; emails are sent only on a paid plan"}}),
    "BackupInfo": obj({"name": S, "kind": {**S, "enum": ["daily", "manual", "pre-restore"]}, "size": I, "created": DT}),
    "Attachment": obj({"id": S, "venue_id": S, "booking_id": S, "name": S, "content_type": S, "size": I, "file_key": S, "created_at": DT}),
    "EmailTemplate": obj({"off": B, "on": B, "subject": I18N, "body": I18N}, desc="the venue's text for one email; a missing language uses the default"),
    "EmailSettings": obj({"replyTo": {**S, "format": "email"}, "staffTo": arr({**S, "format": "email"}),
                          "manageUrl": {**S, "description": "https page with the booking widget; emails link there for changes"},
                          "reminderHours": {**I, "description": "0 = 24"}, "thankYouHours": {**I, "description": "0 = 2"},
                          "reviewUrl": {**S, "description": "https review page for the thank-you email"}, "summaryHour": {**I, "description": "venue-local hour of the daily summary (0 = 7)"}, "templates": {"type": "object", "additionalProperties": ref("EmailTemplate"),
                          "description": "by kind: confirmation, request_received, request_accepted, request_declined, changed, cancelled, reminder, staff_new, staff_changed, staff_cancelled"},
                          "look": ref("EmailLook")}),
    "EmailLook": obj({"header": {**S, "enum": ["name", "logo", "banner"], "description": "name on the header colour (default), logo above the name, or a banner image"},
                      "image": {**S, "description": "file name from PUT …/email-image"}, "imageW": I, "imageH": I,
                      "headerBg": HEX, "headerFg": HEX, "accent": {**HEX, "description": "buttons and links"}, "background": {**HEX, "description": "around the email"}},
                     desc="how the venue's emails look; empty colours use the widget's"),
    "Email": obj({"id": S, "venue_id": S, "booking_id": S, "kind": S, "status": {**S, "enum": ["pending", "sent", "failed", "gave_up"]},
                  "attempts": I, "error": S, "provider_id": S, "created_at": DT, "sent_at": DT}),
    "EmailDraft": obj({"kind": S, "lang": {**S, "enum": ["en", "de"]}, "template": ref("EmailTemplate"), "look": ref("EmailLook"),
                       "to": {**S, "description": "test recipient, admin token only (signed-in users get it at their own address)"}}, ["kind"]),
    "PlatformEmails": obj({"templates": {"type": "object", "additionalProperties": ref("EmailTemplate")}, "kinds": arr(S), "langs": arr(S),
                           "placeholders": arr(S), "defaults": {"type": "object", "description": "language → kind → {subject, body}"}}),
    "GuestProfile": obj({"manual": {**B, "description": "created by hand (read-only)"}, "salutation": {**S, "enum": ["", "mr", "ms", "mx"]},
                         "name": {**S, "description": "overrides the name from bookings"}, "company": S, "street": S, "zip": S, "city": S, "country": S,
                         "email": {**S, "description": "for guests created by hand"}, "phone": {**S, "description": "for guests created by hand"}, "phone2": S,
                         "tags": {**arr(S), "description": "set with PUT …/tags; left out here, the guest keeps theirs"},
                         "fields": {**ref("FieldValues"), "description": "the venue's guest fields; left out, the guest keeps theirs"},
                         "newsletter": {**ref("Consent"), "description": "read-only: only the guest gives consent (staff can withdraw it)"}},
                        desc="what staff keep about a guest beyond the bookings; one line of at most 200 characters per field"),
    "Consent": obj({"status": {**S, "enum": ["pending", "confirmed", "unsubscribed"]}, "email": S, "name": S, "bookingId": S, "lang": S, "source": {**S, "enum": ["centralplanner"], "description": "set when taken over from a CentralPlanner export"},
                    "text": {**S, "description": "the consent text the guest ticked"}, "nonce": {**S, "description": "internal: part of the email link (useless without the server key)"}, "proof": {**S, "description": "internal: proves the confirmation came from the email link"}, "askedAt": DT, "confirmedAt": DT, "unsubscribedAt": DT},
                   desc="a guest's newsletter consent and its proof"),
    "Subscriber": obj({"key": S, "name": S, "email": S, "lang": S, "confirmedAt": DT, "source": {**S, "enum": ["centralplanner"], "description": "taken over from CentralPlanner; absent: confirmed by the link in our email (double opt-in). The CSV has source double_opt_in or centralplanner"}}),
    "Webhook": obj({"id": S, "url": S, "events": arr({**S, "enum": ["booking.created", "booking.confirmed", "booking.changed", "booking.cancelled", "booking.paid"]}),
                    "description": S, "disabled": B, "createdBy": S, "createdAt": DT,
                    "secret": {**S, "description": "whsec_…, only when created or rotated"}}),
    "WebhookInput": obj({"url": {**S, "maxLength": 500}, "events": arr(S), "description": {**S, "maxLength": 100}, "disabled": B},
                        desc="create: url and events required"),
    "WebhookDelivery": obj({"id": {**S, "description": "the event id (webhook-id header)"}, "webhook_id": S, "event": S, "booking_id": S,
                            "status": {**S, "enum": ["pending", "sent", "failed", "gave_up"]}, "attempts": I,
                            "code": {**I, "description": "the endpoint's last HTTP status (0: no answer)"}, "error": S,
                            "created_at": DT, "tried_at": DT, "sent_at": DT}),
    "WebhookEvent": obj({"id": S, "type": {**S, "enum": ["booking.created", "booking.confirmed", "booking.changed", "booking.cancelled", "booking.paid", "ping"]},
                         "createdAt": DT, "venueId": S, "data": obj({"booking": ref("Booking")})},
                        desc="what a webhook receives (POST, JSON). data.booking is the booking as it is when sent; ping has empty data"),
    "Invite": obj({"id": S, "email": S, "role": ROLE, "invited_by": S, "created_at": DT, "expires_at": DT}),
    "APIKey": obj({"id": {**S, "description": "short handle, for revoking"}, "name": S, "prefix": {**S, "description": "the secret's first characters"},
                   "scope": ROLE, "createdBy": S, "createdAt": DT, "lastUsedAt": DT, "revokedAt": DT}),
    "Guest": obj({"key": S, "name": S, "email": S, "phone": S, "visits": I, "upcoming": I, "cancelled": I, "noShows": I, "spent": CENTS,
                  "lastVisit": DT, "nextVisit": DT, "note": S, "company": S, "tags": arr(S), "profile": ref("GuestProfile")}),
}

P_VENUE = {"name": "venue", "in": "path", "required": True, "schema": S}
P_ID = {"name": "id", "in": "path", "required": True, "schema": S}
P_ATT = {"name": "att", "in": "path", "required": True, "schema": S}
P_USER = {"name": "user", "in": "path", "required": True, "schema": S, "description": "user id"}
P_NAME = {"name": "name", "in": "path", "required": True, "schema": S, "description": "backup file name from the list"}
P_KEY = {"name": "key", "in": "path", "required": True, "schema": S, "description": "guest key from the guest list"}
def q(name, schema, req=False, desc=None):
    p = {"name": name, "in": "query", "required": req, "schema": schema}
    if desc: p["description"] = desc
    return p
NOTIFY = q("notify", {**S, "enum": ["0", "1"]}, desc="0 = don't email the guest (default: email)")
TOKEN = {"name": "X-Manage-Token", "in": "header", "required": True, "schema": S, "description": "the booking's manage token"}
SEARCH = [q("offer", S, True), q("guests", I, True), q("date", DATE, True), q("duration", I, True),
          q("seating", S, False, "resource type the guest chose among the offer's alternatives (terrace rather than inside); empty = no preference")]

def json_body(schema): return {"required": True, "content": {"application/json": {"schema": schema}}}
def ok(schema, code="200", desc="OK"): return {code: {"description": desc, "content": {"application/json": {"schema": schema}}}}
ERR = {"default": {"description": "error (401 unauthorized, 429 rate_limited, 4xx/5xx with a code)", "content": {"application/json": {"schema": ref("Error")}}}}
def op(tag, summary, params=None, body=None, resp=None, admin=False, desc=None):
    o = {"tags": [tag], "summary": summary, "responses": {**(resp or {"204": {"description": "done"}}), **ERR}}
    if params: o["parameters"] = params
    if body: o["requestBody"] = body
    if desc: o["description"] = desc
    if admin: o["security"] = [{"admin": []}]
    return o

paths = {
    "/healthz": {"get": op("system", "Health check", resp=ok({"type": "object"}))},
    "/v1/openapi.json": {"get": op("system", "This document", resp=ok({"type": "object"}))},
    "/v1/docs": {"get": op("system", "This document as a page (Swagger UI)", resp={"200": {"description": "HTML", "content": {"text/html": {"schema": S}}}})},
    "/v1/docs/{file}": {"get": op("system", "The page's script and style", [{"name": "file", "in": "path", "required": True, "schema": S}],
        resp={"200": {"description": "file"}})},
    "/v1/venues/{venue}": {"get": op("widget", "Venue, offers and widget theme", [P_VENUE], resp=ok(ref("Venue")))},
    "/v1/venues/{venue}/pictures/{pic}": {"get": op("widget", "A logo or offer photo (JPEG or PNG; cached for a year, ids never change content)", [P_VENUE, {"name": "pic", "in": "path", "required": True, "schema": PICTURE}],
        resp={"200": {"description": "the picture", "content": {"image/jpeg": {"schema": {"type": "string", "format": "binary"}}, "image/png": {"schema": {"type": "string", "format": "binary"}}}}, "404": {"description": "no such picture"}})},
    "/v1/admin/venues/{venue}/pictures": {"post": op("admin", "Upload a logo or offer photo (JPEG, PNG or WebP, max 10 MB, 40 megapixels); answers its id for theme.logo or an offer's picture", [P_VENUE],
        {"required": True, "content": {"multipart/form-data": {"schema": obj({"file": {"type": "string", "format": "binary"}}, ["file"])}}},
        ok(obj({"id": PICTURE}), "201"), admin=True, desc="The picture is drawn anew (no metadata kept), at most 1600 px wide or high, stored as JPEG or, with transparency, PNG. Uploads no saved settings use are removed after a day; at most 60 per venue.")},
    "/v1/venues/{venue}/availability/range": {"get": op("widget", "Bookable start times for several days (at most 14)",
        [P_VENUE, *[p for p in SEARCH if p["name"] != "date"], q("from", DATE, True, "first date"), q("to", DATE, True, "last date (included)")],
        resp=ok(obj({"days": arr(obj({"date": DATE, "slots": arr(ref("Slot"))}))})))},
    "/v1/admin/venues/{venue}/api-keys": {
        "get": op("admin", "The venue's API keys (admin only; never the secret)", [P_VENUE], resp=ok(obj({"keys": arr(ref("APIKey"))})), admin=True),
        "post": op("admin", "Create an API key (admin only); the secret is in this answer only", [P_VENUE],
            json_body(obj({"name": {**S, "maxLength": 60}, "scope": ROLE}, ["name", "scope"])),
            ok(obj({"key": ref("APIKey"), "secret": {**S, "description": "vk_…: send as Authorization: Bearer; shown once"}}), "201"), admin=True,
            desc="At most 10 active keys per venue.")},
    "/v1/admin/venues/{venue}/load": {"get": op("admin", "How full each date is (at most 42 days): per resource type the share of opening time taken, the day as full as its fullest type; bookings and guests", [P_VENUE,
        q("from", DATE, True), q("to", DATE, True, "included")],
        resp=ok(obj({"days": arr(obj({"date": DATE, "open": B, "rate": {"type": "number", "description": "0 free … 1 full (its fullest resource type)"}, "types": arr(obj({"type": S, "name": {"type": "object", "additionalProperties": S}, "rate": {"type": "number"}})), "bookings": I, "guests": I}))})), admin=True)},
    "/v1/admin/venues/{venue}/check": {"get": op("admin", "Quick check for a phone call: does the party fit at this time (staff rules: online pauses and lead times don't apply)? With the resources it would take, the nearest other free times that day (up to 4, by time) and the same time on the next 7 days where it fits", [P_VENUE,
        *[p for p in SEARCH if p["name"] != "seating"], q("start", {**S, "pattern": "^[0-2][0-9]:[0-5][0-9]$"}, True, "time of day, HH:MM"),
        q("resources", S, desc="comma-separated resource ids staff chose (e.g. lane-3,lane-4): the booking must use them")],
        resp=ok(obj({"fits": B, "open": {**B, "description": "the venue opens that day"}, "past": {**B, "description": "the asked time has gone by (earlier today)"}, "option": ref("CheckSlot"),
            "sameDay": arr(ref("CheckSlot")), "otherDays": arr(ref("CheckSlot")), "starts": {**arr(DT), "description": "every start that fits that day"}})), admin=True)},
    "/v1/admin/venues/{venue}/invites/{id}": {"delete": op("admin", "Withdraw an invite to the team", [P_VENUE, P_ID], admin=True)},
    "/v1/admin/venues/{venue}/api-keys/{id}": {"delete": op("admin", "Revoke an API key (admin only); other servers stop accepting it within 30 seconds",
        [P_VENUE, {"name": "id", "in": "path", "required": True, "schema": S}], resp=ok(ref("APIKey")), admin=True)},
    "/v1/admin/venues/{venue}/webhooks": {
        "get": op("admin", "The venue's webhooks (never the secret) and the events they can get", [P_VENUE],
            resp=ok(obj({"webhooks": arr(ref("Webhook")), "events": arr(S)})), admin=True),
        "post": op("admin", "Add a webhook (at most 10); the secret is in this answer only", [P_VENUE], json_body(ref("WebhookInput")),
            ok(ref("Webhook"), "201"), admin=True, desc="The URL must be https:// on a public address, port 443 or 8443; redirects are not followed.")},
    "/v1/admin/venues/{venue}/webhooks/{id}": {
        "patch": op("admin", "Change a webhook (fields left out stay)", [P_VENUE, P_ID], json_body(ref("WebhookInput")), ok(ref("Webhook")), admin=True),
        "delete": op("admin", "Remove a webhook", [P_VENUE, P_ID], admin=True)},
    "/v1/admin/venues/{venue}/webhooks/{id}/secret": {"post": op("admin", "Give a webhook a new secret (in this answer only); the old one stops at once",
        [P_VENUE, P_ID], resp=ok(ref("Webhook")), admin=True)},
    "/v1/admin/venues/{venue}/webhooks/{id}/test": {"post": op("admin", "Send a ping now and return the logged delivery (never retried)",
        [P_VENUE, P_ID], resp=ok(ref("WebhookDelivery")), admin=True)},
    "/v1/admin/venues/{venue}/webhooks/{id}/deliveries": {"get": op("admin", "The webhook's last 50 deliveries, newest first (kept 30 days)",
        [P_VENUE, P_ID], resp=ok(obj({"deliveries": arr(ref("WebhookDelivery"))})), admin=True)},
    "/v1/venues/{venue}/availability": {"get": op("widget", "Bookable start times for a day", [P_VENUE, *SEARCH,
        q("booking", S, desc="with X-Manage-Token: the times this booking can move to (its own slot included)"),
        {**TOKEN, "required": False, "description": "the booking's manage token (with ?booking=)"}],
        resp=ok(SLOTS))},
    "/v1/venues/{venue}/suggest": {"get": op("widget", "Nearest alternatives when a time is taken", [P_VENUE, *SEARCH, q("start", DT, True)],
        resp=ok(obj({"slots": arr(ref("Slot"))})))},
    "/v1/venues/{venue}/quote": {"post": op("widget", "Price for offer, party size, duration and selection", [P_VENUE],
        json_body(obj({"offer": S, "guests": I, "duration": I, "selection": ref("Selection")}, ["offer", "guests", "duration"])), ok(ref("Quote")))},
    "/v1/venues/{venue}/challenge": {"get": op("widget", "Robot check for one free-text question, or with for=find for one Find my booking request (ALTCHA v2, PBKDF2/SHA-256)", [P_VENUE, q("for", {**S, "enum": ["find"]})],
        resp=ok(obj({"parameters": {"type": "object", "description": "algorithm, nonce, salt, cost, keyLength, keyPrefix, keySignature, expiresAt, data.venue"},
                     "signature": S})),
        desc="Solve it with an ALTCHA v2 solver (altcha-lib: find the counter whose PBKDF2 key starts with keyPrefix) and send `{challenge, solution}` as `proof` to /ask. Valid for 10 minutes, once, for this venue.")},
    "/v1/venues/{venue}/ask": {"post": op("widget", "Free-text search: bookable proposals for a guest's question", [P_VENUE],
        json_body(obj({"text": {**S, "maxLength": 500}, "lang": {**S, "enum": ["en", "de"]},
                       "offers": {**arr(S), "description": "only these offers (the widget's filter)"},
                       "proof": obj({"challenge": {"type": "object", "description": "as received from GET …/challenge"},
                                     "solution": obj({"counter": I, "derivedKey": S})},
                                    desc="the solved robot check (ALTCHA payload); without it: 403 robot_check")}, ["text", "proof"])),
        ok(obj({"understood": obj({"offer": S, "guests": I, "date": S, "from": S, "to": S, "duration": I}),
                "options": arr(obj({"offer": S, "guests": I, "date": DATE, "duration": I,
                                    "times": arr(obj({"start": DT, "end": DT, "price": CENTS, "deposit": CENTS})),
                                    "uses": arr(obj({"type": S, "name": I18N, "count": {**I, "description": "0 for shared areas (pools)"}}))},
                                   desc="one per offer (the understood one first), best time first; uses: e.g. 1 table + 2 lanes")),
                "proposals": arr(obj({"offer": S, "guests": I, "date": DATE, "duration": I, "start": DT, "end": DT, "price": CENTS, "deposit": CENTS}))})),
        desc="A language model reads the text; times and prices come from the engine (only bookable times). 404 assistant_off, 503 assistant_unavailable, 429 rate_limited (10 per minute per client, 500 per venue and day, 50 on a trial).")},
    "/v1/venues/{venue}/bookings": {"post": op("widget", "Book (guest)", [P_VENUE], json_body(ref("GuestBookingRequest")),
        ok(ref("GuestBooking"), "201", "booked; with a deposit the status is pending_payment until paid"),
        desc="All-or-nothing: every resource the offer needs is booked at once, or nothing (409 unavailable, with details.alternatives).")},
    "/v1/bookings/{id}": {
        "get": op("guest", "The guest's booking (manage link)", [P_ID, TOKEN], resp=ok(ref("GuestBooking"))),
        "patch": op("guest", "Change the booking (guest)", [P_ID, TOKEN], json_body(ref("ChangeRequest")), ok(ref("GuestBooking")),
            desc="Until the change deadline of the offer's policy (409 too_late); 409 not_online when the venue doesn't allow online changes or the change touches a fixed part. All-or-nothing: if the new time doesn't fit, the booking stays."),
    },
    "/v1/bookings/{id}/cancel": {"post": op("guest", "Cancel (guest)", [P_ID, TOKEN], resp=ok(ref("GuestBooking")),
        desc="Until the cancel deadline (409 too_late; 409 not_online when the venue doesn't allow online cancellation); refundDue says what is refunded.")},
    "/v1/bookings/{id}/pay": {"post": op("guest", "Pay the deposit online", [P_ID, TOKEN], body={"type": "object", "properties": {"returnUrl": {"type": "string", "description": "the https page the guest booked on; Mollie sends the guest back there with ?paid_booking=<id>"}}},
        resp=ok({"type": "object", "properties": {"checkoutUrl": {"type": "string"}}}),
        desc="With the venue's Mollie account connected (Mollie Connect): answers checkoutUrl, Mollie's payment page; the deposit goes into the venue's account and the booking is confirmed when Mollie reports it paid. With SIMULATE_PAYMENTS (development) it is confirmed at once and answers the booking. 404 when the venue takes no online payments, 409 when there is nothing to pay online.")},
    "/v1/bookings/{id}/transfer": {"post": op("guest", "Pay the deposit by bank transfer instead", [P_ID, TOKEN], resp=ok(ref("GuestBooking")),
        desc="Only while the online hold runs and when the booking's transfer is offered (see transfer in the booking). The booking stays reserved until the transfer is due; the bank details go out by email. 400 when not offered, 409 too_late after the hold.")},
    "/book/{venue}": {"get": op("guest", "The venue's booking page (HTML)", [P_VENUE, q("lang", {**S, "enum": ["en", "de", "fr"]}, desc="else the browser's language, else the venue's")],
        resp={"200": {"description": "HTML page with the booking widget in the venue's look, contact details, opening hours, legal and privacy notice", "content": {"text/html": {"schema": S}}}},
        desc="For venues without a website (bookingPage.on in the venue config). 404 page when it is off or the venue is unknown. Emails link here for changes when the venue set no page of its own.")},
    "/v1/newsletter/{id}": {
        "get": op("guest", "The guest's newsletter page (the link in the confirmation email); changes nothing", [P_ID,
            q("t", S, True, "the link's secret"), q("a", {**S, "enum": ["unsubscribe"]}, desc="ask to unsubscribe instead"), q("lang", {**S, "enum": ["en", "de"]})],
            resp={"200": {"description": "HTML page", "content": {"text/html": {"schema": S}}}}),
        "post": op("guest", "Confirm or withdraw the newsletter (the page's button; form-encoded t, a = confirm|unsubscribe, lang)", [P_ID],
            {"required": True, "content": {"application/x-www-form-urlencoded": {"schema": obj({"t": S, "a": {**S, "enum": ["confirm", "unsubscribe"]}, "lang": S}, ["t", "a"])}}},
            resp={"200": {"description": "HTML page", "content": {"text/html": {"schema": S}}}}, desc="404 page when the link is wrong or no longer fits the consent.")},
    "/": {"post": op("system", "Scheduled job (Scaleway CRON trigger); only when the server has CRON_SECRET",
        body=json_body(obj({"job": {**S, "enum": ["daily-backups", "emails"]}, "secret": S}, ["job", "secret"])),
        resp=ok(obj({"job": S, "errors": arr(S)})), desc="401 with a wrong secret; 404 when scheduled jobs are off. daily-backups: call it hourly, each venue is backed up once per day after BACKUP_HOUR venue time.")},
    "/v1/auth/config": {"get": op("system", "Where the admin app signs in (Eurobase Auth project URL and public key)",
        resp=ok(obj({"url": S, "publicKey": S, "enabled": B})))},
    "/v1/me": {"get": op("admin", "The signed-in user, superuser flag and their venues", resp=ok(obj({"user": obj({"id": S, "email": S}),
        "super": B, "dev": B, "venues": arr(ref("MyVenue"))})), admin=True)},
    "/v1/me/venues": {"post": op("admin", "Create a venue (self-service signup); the caller becomes its admin",
        body=json_body(obj({"name": S, "timeZone": S, "lang": {**S, "enum": ["en", "de"]},
                            "kind": {**S, "enum": ["bowling", "party", "restaurant"], "description": "template to start from (default bowling)"},
                            "units": {**I, "minimum": 1, "maximum": 60, "description": "lanes, party rooms or tables; default per template"},
                            "opens": {**S, "example": "14:00"}, "closes": {**S, "example": "23:00", "description": "before opens: past midnight"},
                            "closedDays": {**arr(I), "description": "0 = Sunday … 6 = Saturday"},
                            "description": {**S, "maxLength": 300, "description": "one line for guests"}}, ["name", "timeZone"])),
        resp=ok(ref("MyVenue"), "201"), admin=True, desc="409 too_many_venues after 5 own venues.")},
    "/v1/admin/venues/{venue}/members": {
        "get": op("admin", "The venue's team and open invites (admin only)", [P_VENUE], resp=ok(obj({"members": arr(ref("Membership")), "invites": arr(ref("Invite"))})), admin=True),
        "post": op("admin", "Add someone to the team (admin only): an existing account joins at once (201); otherwise the address is invited by email (202) and joins when it first signs in (30 days)", [P_VENUE],
            json_body(obj({"email": S, "role": ROLE}, ["email", "role"])), {**ok(ref("Membership"), "201"), **ok(obj({"invite": ref("Invite")}), "202", "invited")}, admin=True),
    },
    "/v1/admin/venues/{venue}/members/{user}": {
        "patch": op("admin", "Change a member's role (admin only)", [P_VENUE, P_USER], json_body(obj({"role": ROLE}, ["role"])),
            ok(ref("Membership")), admin=True, desc="409 last_owner: a venue keeps at least one admin."),
        "delete": op("admin", "Remove a member (admin only)", [P_VENUE, P_USER], admin=True, desc="409 last_owner: a venue keeps at least one admin."),
    },
    "/v1/admin/venues/{venue}/day": {"get": op("admin", "Day plan: bookings, allocations and blocks", [P_VENUE, q("date", DATE, True)],
        resp=ok(ref("Day")), admin=True)},
    "/v1/admin/venues/{venue}/config": {
        "get": op("admin", "Venue configuration", [P_VENUE], resp=ok({"type": "object"}), admin=True),
        "put": op("admin", "Save venue configuration", [P_VENUE, q("force", S, desc="1: save although resources with future bookings are removed")],
            json_body({"type": "object"}), ok({"type": "object"}), admin=True,
            desc="400 invalid_config (details: {code, args}); 409 config_conflict when removed resources have future bookings (details.orphans)"),
    },
    "/v1/admin/venues/{venue}/config/validate": {"post": op("admin", "Check a configuration without saving", [P_VENUE], json_body({"type": "object"}),
        ok(obj({"valid": B, "error": obj({"code": S, "args": {"type": "object"}})})), admin=True)},
    "/v1/admin/venues/{venue}/bookings": {"get": op("admin", "Bookings by start time, a page at a time", [P_VENUE,
        q("from", S, desc="date (YYYY-MM-DD) or RFC 3339 time; default today"), q("to", S, desc="date (included) or RFC 3339 time; default from + 30 days; at most 367 days"),
        q("status", {**S, "enum": ["pending_payment", "requested", "confirmed", "cancelled"]}), q("limit", {**I, "minimum": 1, "maximum": 500, "default": 100}),
        q("cursor", S, desc="nextCursor of the previous page"),
        q("ref", S, desc="a booking reference from the emails (e.g. E6EAE1E4; spaces, '-' and '#' ignored): the bookings with it, any date and status; the other parameters are ignored. 400 when it can't be a reference")],
        resp=ok(obj({"bookings": arr(ref("Booking")), "total": {**I, "description": "bookings that match, all pages; on the first page only (no cursor)"},
                     "nextCursor": {**S, "description": "absent on the last page"}})), admin=True),
        "post": op("admin", "Book (staff; may choose exact resources)", [P_VENUE, NOTIFY], json_body(ref("BookingRequest")),
        ok(ref("Booking"), "201"), admin=True)},
    "/v1/admin/venues/{venue}/series": {"post": op("admin", "Recurring booking (daily, weekly, monthly, Nth or last weekday)", [P_VENUE, NOTIFY], json_body(ref("SeriesRequest")),
        {**ok(ref("SeriesResult"), "201", "booked; conflicts listed per date"), **ok(ref("SeriesResult"), "200", "dry run")}, admin=True)},
    "/v1/admin/venues/{venue}/backups": {
        "get": op("admin", "Backups of the venue (newest first)", [P_VENUE], resp=ok(obj({"backups": arr(ref("BackupInfo")), "keepDays": I})), admin=True,
            desc="Daily backups (and safety backups taken before a restore) are kept keepDays days; manual ones until deleted."),
        "post": op("admin", "Back up now", [P_VENUE], resp=ok(ref("BackupInfo"), "201"), admin=True),
    },
    "/v1/admin/venues/{venue}/backups/{name}": {
        "get": op("admin", "Download a backup (gzip'd JSON)", [P_VENUE, P_NAME],
            resp={"200": {"description": "the backup file", "content": {"application/gzip": {"schema": {"type": "string", "format": "binary"}}}}}, admin=True),
        "delete": op("admin", "Delete a backup", [P_VENUE, P_NAME], admin=True),
    },
    "/v1/admin/venues/{venue}/backups/{name}/restore": {"post": op("admin", "Restore a stored backup (replaces all of the venue's data)", [P_VENUE, P_NAME],
        resp=ok(obj({"restored": B, "safetyBackup": ref("BackupInfo")})), admin=True,
        desc="A safety backup of the current state is taken first (restore it to undo). If the restore stops halfway, run it again.")},
    "/v1/admin/venues/{venue}/restore": {"post": op("admin", "Restore an uploaded backup file", [P_VENUE],
        {"required": True, "content": {"multipart/form-data": {"schema": obj({"file": {"type": "string", "format": "binary"}}, ["file"])}}},
        ok(obj({"restored": B, "safetyBackup": ref("BackupInfo")})), admin=True, desc="400 invalid_backup when the file is not a backup of this venue.")},
    "/v1/admin/venues/{venue}/billing": {"get": op("admin", "The venue's plan and payments: access (ok, grace, frozen, locked and why), plan, tier, paid period, the paid tiers with their monthly price, and whether online payment is set up. Reachable while the venue is closed (every other admin route answers 402 payment_required then; the widget routes 403 venue_paused).", [P_VENUE],
        resp=ok(obj({"access": obj({"state": {**S, "enum": ["ok", "grace", "frozen", "locked"]}, "reason": {**S, "enum": ["trial_ended", "cancelled", "payment_failed"]}, "lockAt": DT}),
            "plan": S, "tier": S, "trialEnds": DT, "paidUntil": DT, "canceledAt": DT, "subscribed": B, "online": B,
            "tiers": arr(obj({"tier": S, "amount": I, "currency": S})), "vat": B, "country": S, "vatId": S,
            "prices": {"type": "object", "description": "each tier's monthly price for this venue (the tier's amount is the net; with vat on, Estonian VAT is added unless reverse charge or outside the EU)",
                "additionalProperties": obj({"net": I, "vat": I, "gross": I, "rate": {**I, "description": "basis points (2400 = 24 %)"}, "reverseCharge": B, "note": S})}})), admin=True)},
    "/v1/admin/venues/{venue}/billing/details": {"put": op("admin", "Set the venue's billing country (ISO code, \"\" for none) and VAT number (\"\" for none), for invoices and VAT: an EU business outside Estonia with a VAT number of its country pays no VAT (reverse charge). A running subscription's next charge follows. Answers the billing view; 400 invalid_vat_id.", [P_VENUE],
        {"required": True, "content": {"application/json": {"schema": obj({"country": S, "vatId": S})}}}, ok({"type": "object"}), admin=True)},
    "/v1/admin/venues/{venue}/billing/checkout": {"post": op("admin", "Start a subscription: answers the Mollie checkout page of the first payment (one month of the tier). When it's paid, the plan is paid and the subscription is charged monthly from a month later. 409 wrong_state while a subscription runs or a payment is overdue; 503 billing_offline without Mollie.", [P_VENUE],
        {"required": True, "content": {"application/json": {"schema": obj({"tier": {**S, "enum": ["basic", "pro"]}, "lang": S}, ["tier"])}}}, ok(obj({"url": S})), admin=True)},
    "/v1/admin/venues/{venue}/billing/pay-now": {"post": op("admin", "Settle an overdue plan: the Mollie page for one month's price (any method that can be charged again); the subscription then continues on it.", [P_VENUE], resp=ok(obj({"url": S})), admin=True)},
    "/v1/admin/venues/{venue}/billing/payment-method": {"post": op("admin", "Set up a new payment method for the running subscription: a Mollie page that charges nothing.", [P_VENUE], resp=ok(obj({"url": S})), admin=True)},
    "/v1/admin/venues/{venue}/billing/tier": {"post": op("admin", "Switch a running subscription to another tier ({tier}): the new tier's features at once, the next monthly charge at its price. Answers the billing view.", [P_VENUE], body={"type": "object", "properties": {"tier": {"type": "string"}}}, resp=ok({"type": "object"}), admin=True)},
    "/v1/admin/venues/{venue}/billing/cancel": {"post": op("admin", "Cancel the subscription: the venue stays open until the paid period ends, nothing is refunded. Answers the billing view.", [P_VENUE], resp=ok({"type": "object"}), admin=True)},
    "/v1/admin/venues/{venue}/billing/resume": {"post": op("admin", "Undo a cancel before the paid period ends (charged again from its end). Answers the billing view.", [P_VENUE], resp=ok({"type": "object"}), admin=True)},
    "/v1/admin/venues/{venue}/billing/invoices/{number}": {"get": op("admin", "One of the venue's invoices as a PDF (its number; the billing view lists them with their payments).", [P_VENUE, {"name": "number", "in": "path", "required": True, "schema": I}],
        resp={"200": {"description": "PDF", "content": {"application/pdf": {"schema": {"type": "string", "format": "binary"}}}}}, admin=True)},
    "/v1/admin/venues/{venue}/dpa": {
        "get": op("admin", "The data processing agreement (Art. 28 GDPR): its current version, and which version the venue accepted, when and by whom.", [P_VENUE],
            resp=ok(obj({"version": S, "accepted": S, "acceptedAt": DT, "acceptedBy": S, "current": B})), admin=True),
        "post": op("admin", "Accept the current version of the data processing agreement for the venue (an admin of the venue, signed in as a person; not in the demo). 400 when version isn't the current one. Answers the same as GET.", [P_VENUE],
            {"required": True, "content": {"application/json": {"schema": obj({"version": S}, ["version"])}}}, ok({"type": "object"}), admin=True)},
    "/v1/platform/overview": {"get": op("platform", "Superusers: key figures (venues by plan, bookings made today / 7 / 30 days and the online share, guests in 30 days, free-text questions against the daily cap, the waiting list) and what needs attention (trials ending, payment issues, closed or inactive venues, incomplete setup, data processing agreement not accepted, failed emails, unanswered questions, missing nightly backups, overdue background jobs). The website's demo venue, demo sessions and imported bookings are left out; snoozed entries are only counted.", [],
        resp=ok({"type": "object"}))},
    "/v1/platform/attention/snooze": {"post": op("platform", "Superusers: hide a needs-attention entry (its key) for 1 to 90 days; 0 shows it again. Answers the overview.", [],
        {"required": True, "content": {"application/json": {"schema": obj({"key": S, "days": I}, ["key", "days"])}}}, ok({"type": "object"}))},
    "/v1/admin/venues/{venue}/messages": {
        "get": op("admin", "Messages: the venue's conversations with the platform and the platform's announcements, newest first, each with unread; unread: how many have something the venue hasn't read. Reachable while the venue is closed.", [P_VENUE],
            resp=ok(obj({"threads": arr({"type": "object"}), "unread": I})), admin=True),
        "post": op("admin", "Contact support: start a conversation (subject, body). The platform's superusers are emailed. Answers the thread with its messages.", [P_VENUE],
            {"required": True, "content": {"application/json": {"schema": obj({"subject": S, "body": S}, ["subject", "body"])}}}, ok({"type": "object"}), admin=True)},
    "/v1/admin/venues/{venue}/messages/{thread}": {
        "get": op("admin", "A conversation (or announcement) with its messages; marks it read for the venue.", [P_VENUE, {"name": "thread", "in": "path", "required": True, "schema": S}], resp=ok({"type": "object"}), admin=True),
        "post": op("admin", "Answer in a conversation (body); it waits for the platform again. 409 announcement for an announcement.", [P_VENUE, {"name": "thread", "in": "path", "required": True, "schema": S}],
            {"required": True, "content": {"application/json": {"schema": obj({"body": S}, ["body"])}}}, ok({"type": "object"}), admin=True)},
    "/v1/platform/inbox": {
        "get": op("platform", "Superusers: every conversation and announcement, newest first, with the venue's name and unread; counts by status. status=open|waiting|closed|announcements filters.", [q("status", S)],
            resp=ok(obj({"threads": arr({"type": "object"}), "unread": I, "counts": {"type": "object"}}))),
        "post": op("platform", "Superusers: start a conversation with a venue's admins (venueId, subject, body; they are emailed), or without venueId an announcement every venue sees (email: also email every venue's admins).", [],
            {"required": True, "content": {"application/json": {"schema": obj({"venueId": S, "subject": S, "body": S, "email": B}, ["subject", "body"])}}}, ok({"type": "object"}))},
    "/v1/platform/inbox/{thread}": {
        "get": op("platform", "Superusers: a conversation with all its messages, internal notes included; marks it read for the platform.", [{"name": "thread", "in": "path", "required": True, "schema": S}], resp=ok({"type": "object"})),
        "post": op("platform", "Superusers: answer (emailed to the venue's admins; the thread then waits for the venue) or add an internal note (internal: true; only superusers see it).", [{"name": "thread", "in": "path", "required": True, "schema": S}],
            {"required": True, "content": {"application/json": {"schema": obj({"body": S, "internal": B}, ["body"])}}}, ok({"type": "object"})),
        "put": op("platform", "Superusers: set a conversation open, waiting or closed.", [{"name": "thread", "in": "path", "required": True, "schema": S}],
            {"required": True, "content": {"application/json": {"schema": obj({"status": {**S, "enum": ["open", "waiting", "closed"]}}, ["status"])}}}, ok({"type": "object"}))},
    "/v1/platform/saved-replies": {
        "get": op("platform", "Superusers: the saved replies (id, title, body).", [], resp=ok(obj({"replies": arr(obj({"id": S, "title": S, "body": S}))}))),
        "put": op("platform", "Superusers: replace the saved replies (at most 100; unique ids).", [],
            {"required": True, "content": {"application/json": {"schema": obj({"replies": arr(obj({"id": S, "title": S, "body": S}))}, ["replies"])}}}, ok({"type": "object"}))},
    "/v1/venues/{venue}/find-booking": {"post": op("widget", "Find my booking: a guest who lost the link gives their email address; each of their upcoming bookings at the venue (at most 10) is emailed to that address with its manage link, once a day per booking. The answer is always 202 and never says whether there are bookings. Needs a robot check from GET …/challenge?for=find; 10 per client address and hour, 3 per address and day. 403 venue_paused while the venue is closed.", [P_VENUE],
        {"required": True, "content": {"application/json": {"schema": obj({"email": S, "proof": {"type": "object"}}, ["email", "proof"])}}}, {"202": {"description": "sent if found", "content": {"application/json": {"schema": obj({"status": S})}}}})},
    "/v1/platform/venues/{venue}/access": {"post": op("platform", "Superusers: open a venue they don't belong to, with a reason (5 to 300 characters). Logged for the venue (who, when, why) and valid for 2 hours; until then the venue's routes answer 403 access_reason_required. Not needed for the demo venue, demo sessions or a superuser on the venue's team.", [P_VENUE],
        {"required": True, "content": {"application/json": {"schema": obj({"reason": S}, ["reason"])}}}, {"201": {"description": "logged", "content": {"application/json": {"schema": {"type": "object"}}}}})},
    "/v1/admin/venues/{venue}/access-log": {"get": op("admin", "Who of the platform opened the venue's data, when, why and until when (newest first, the last 200).", [P_VENUE],
        resp=ok(obj({"entries": arr(obj({"id": S, "venue_id": S, "email": S, "reason": S, "at": DT, "until": DT}))})), admin=True)},
    "/v1/questions": {"post": op("site", "\"Ask us!\" on the website, without an account: the asker's email address (to answer to) and the question (at most 2000 characters); page (where on the site) and lang (en/de) are optional. Kept for the superusers and emailed to the team. A hidden honeypot field \"website\" must stay empty; 10 per network and hour, 5 per address and day, 60 per hour in all (429).", [],
        {"required": True, "content": {"application/json": {"schema": obj({"email": S, "message": S, "page": S, "lang": S, "website": S}, ["email", "message"])}}}, {"202": {"description": "received", "content": {"application/json": {"schema": obj({"status": S})}}}})},
    "/v1/mollie/deposits": {"post": op("billing", "Mollie's webhook for guests' deposits (?venue=…, form field id). The status is read from the venue's own Mollie account: paid confirms the booking; a payment for a booking that was cancelled or whose slot is gone is refunded.", resp={"200": {"description": "taken"}})},
    "/v1/mollie/connect/callback": {"get": op("billing", "Back from Mollie after connecting a venue's account (code, state); redirects to the admin's settings with ?mollie=connected|declined|no_profile|error.", resp={"303": {"description": "to the admin"}})},
    "/v1/admin/venues/{venue}/mollie": {
        "get": op("admin", "The venue's Mollie connection: available, locked (deposits online need the Pro plan; the website's demo never), connected, failed (reconnect), the account's name, profile, test mode, when and by whom.", [P_VENUE], resp=ok({"type": "object"}), admin=True),
        "delete": op("admin", "Disconnect the venue's Mollie account (guests then pay deposits by bank transfer or on site).", [P_VENUE], resp=ok({"type": "object"}), admin=True)},
    "/v1/admin/venues/{venue}/mollie/connect": {"post": op("admin", "Start connecting the venue's own Mollie account: answers url, Mollie's approval page ({lang}). 403 plan_required below Pro; 409 mollie_unavailable in the demo.", [P_VENUE], body={"type": "object", "properties": {"lang": {"type": "string"}}}, resp=ok({"type": "object", "properties": {"url": {"type": "string"}}}), admin=True)},
    "/v1/billing/mollie": {"post": op("billing", "Mollie's webhook (form field id: a payment id tr_…). Mollie doesn't sign it: the state is read back from Mollie; ids that aren't ours change nothing. 120 per minute per address.", resp={"200": {"description": "taken"}})},
    "/v1/admin/venues/{venue}/bookings/import": {"post": op("admin", "Import bookings from a CentralPlanner bookings export (.xlsx). Without mapping: the file's areas and tables with suggested offers and resources. With mapping: upcoming bookings are checked like staff bookings and booked (the rest listed in failed), past ones become history, cancelled ones stay cancelled, deleted ones are skipped; guest records are completed from the rows. No emails to guests. Importing the same file again adds nothing twice.", [P_VENUE,
        q("dry", {**S, "enum": ["1"]}, desc="1: only say what would happen")],
        {"required": True, "content": {"multipart/form-data": {"schema": obj({"file": {"type": "string", "format": "binary"},
            "mapping": {**S, "description": 'JSON {"areas": {area: offer id or "" to skip}, "tables": {table: resource id or "" to let the engine choose}}'}}, ["file"])}}},
        ok(obj({"scan": {"type": "object"}, "result": {"type": "object"}, "unreadable": arr({"type": "object"})})), admin=True,
        desc="400 file_type, not_booking_export; 413 too_large; 409 busy while another import runs.")},
    "/v1/admin/venues/{venue}/guests/import": {"post": op("admin", "Import guests from a CentralPlanner contacts export (.xlsx): creates guests and fills empty fields of known ones (never overwrites). Newsletter subscriptions confirmed in CentralPlanner are taken over as confirmed (source centralplanner) unless the guest has a consent here or unsubscribed here", [P_VENUE,
        q("dry", {**S, "enum": ["1"]}, desc="1: only count what an import would do, with the first contacts as preview")],
        {"required": True, "content": {"multipart/form-data": {"schema": obj({"file": {"type": "string", "format": "binary"}}, ["file"])}}},
        ok(obj({"result": obj({"contacts": I, "created": I, "updated": I, "unchanged": I, "newsletter": I,
            "problems": arr(obj({"row": I, "code": {**S, "enum": ["invalid_email", "invalid_phone", "too_long", "too_many_tags", "no_name", "invalid", "erased", "newsletter_unknown", "newsletter_no_email", "newsletter_opted_out"]}, "value": S}))}),
            "preview": arr({"type": "object"})})), admin=True,
        desc="400 file_type when the file is not an .xlsx, not_contact_export when it has no name or company columns; 413 too_large above 10 MB; 409 busy while another import runs.")},
    "/v1/admin/venues/{venue}/guests": {"get": op("admin", "Guests (grouped by email or phone, plus guests created by hand)", [P_VENUE, q("q", S),
        q("tag", {**S, "description": "only guests with this tag (any case)"}), q("limit", {**I, "maximum": 500, "default": 200}), q("cursor", S, desc="nextCursor of the previous page"),
        q("order", {**S, "enum": ["visit", "key"], "default": "visit"}, desc="visit: next or last visit first (as in the admin; pages can shift while bookings change). key: by guest key, stable for paging through all guests")],
        resp=ok(obj({"guests": arr(ref("Guest")), "total": I, "nextCursor": {**S, "description": "empty on the last page"}})), admin=True),
        "post": op("admin", "Create a guest by hand (e.g. a club before its first booking)", [P_VENUE],
        json_body(obj({"profile": ref("GuestProfile"), "note": S}, ["profile"])), ok(ref("Guest"), "201"), admin=True,
        desc="Needs a name or company. 409 guest_exists with details.key when the email or phone belongs to a known guest.")},
    "/v1/admin/venues/{venue}/guests/{key}": {
        "get": op("admin", "Guest with all bookings", [P_VENUE, P_KEY], resp=ok(obj({"guest": ref("Guest"), "bookings": arr(ref("Booking"))})), admin=True),
        "delete": op("admin", "Delete the guest's personal data (GDPR)", [P_VENUE, P_KEY], resp=ok(obj({"anonymised": I})), admin=True,
            desc="Refused while the guest has upcoming bookings (409 future_bookings)."),
    },
    "/v1/admin/venues/{venue}/guests/{key}/note": {"put": op("admin", "Staff note about a guest", [P_VENUE, P_KEY], json_body(obj({"note": S})), admin=True)},
    "/v1/admin/venues/{venue}/guests/{key}/profile": {"put": op("admin", "Store a guest's record (salutation, company, address, second phone); empty removes it",
        [P_VENUE, P_KEY], json_body(ref("GuestProfile")), ok(ref("Guest")), admin=True)},
    "/v1/admin/venues/{venue}/guests/{key}/tags": {"put": op("admin", "Set a guest's tags (up to 10, 30 characters each, no comma or #); the rest of the record stays",
        [P_VENUE, P_KEY], json_body(obj({"tags": arr(S)}, ["tags"])), ok(ref("Guest")), admin=True)},
    "/v1/admin/venues/{venue}/guest-tags": {"get": op("admin", "The venue's guest tags, most used first", [P_VENUE],
        resp=ok(obj({"tags": arr(obj({"tag": S, "guests": I}))})), admin=True)},
    "/v1/admin/venues/{venue}/guests/{key}/newsletter/withdraw": {"post": op("admin", "Record that the guest no longer wants the newsletter (staff can't subscribe anyone)",
        [P_VENUE, P_KEY], resp=ok(ref("Guest")), admin=True)},
    "/v1/admin/venues/{venue}/guests/{key}/newsletter/resend": {"post": op("admin", "Send the guest's newsletter confirmation email again (an unconfirmed request only; at most 3 times, 10 minutes apart)",
        [P_VENUE, P_KEY], admin=True, desc="409 wrong_state without an unconfirmed request; 429 too_soon right after another re-send.")},
    "/v1/admin/venues/{venue}/newsletter/subscribers": {"get": op("admin", "Guests who confirmed the newsletter through the email link (admin only), newest first: JSON, or with format=csv a file for a newsletter tool",
        [P_VENUE, q("format", {**S, "enum": ["json", "csv"]})], resp=ok(obj({"subscribers": arr(ref("Subscriber"))})), admin=True)},
    "/v1/admin/venues/{venue}/guests/{key}/merge": {"post": op("admin", "Merge another guest into this one: bookings move, empty fields and the note are taken over, later bookings with the other email/phone land here",
        [P_VENUE, P_KEY], json_body(obj({"from": {**S, "description": "key of the guest to merge in"}}, ["from"])), ok(ref("Guest")), admin=True)},
    "/v1/admin/venues/{venue}/bookings/export": {"get": op("admin", "All bookings (or a period) as an Excel file, one row per booking with its resources, in time order (venue admins, not API keys)", [P_VENUE,
        q("from", DATE, desc="first date (default: no limit)"), q("to", DATE, desc="last date, included (default: no limit)"),
        q("cancelled", {**S, "enum": ["1"]}, desc="1: include cancelled bookings"),
        q("lang", {**S, "enum": ["en", "de"]}, desc="language of the file (default: the venue's)")], resp=ok({"type": "string", "format": "binary"}), admin=True)},
    "/v1/admin/venues/{venue}/guests/{key}/export": {"get": op("admin", "Everything stored about a guest (GDPR): JSON, or with format=xlsx an Excel file to send to the guest", [P_VENUE, P_KEY,
        q("format", {**S, "enum": ["json", "xlsx"]}, desc="xlsx: an Excel file (guest details, bookings, files) in lang"),
        q("lang", {**S, "enum": ["en", "de"]}, desc="language of the Excel file (default: the venue's)")], resp=ok({"type": "object"}), admin=True)},
    "/v1/admin/venues/{venue}/blocks": {"post": op("admin", "Block resources (e.g. private event)", [P_VENUE],
        json_body(ref("BlockRequest")), ok(obj({"block": ref("Block"), "conflicts": arr(ref("Allocation"))}), "201"), admin=True,
        desc="409 block_overlap (details.conflicts) when bookings overlap and force is not set.")},
    "/v1/admin/venues/{venue}/blocks/{id}": {"delete": op("admin", "Remove a block", [P_VENUE, P_ID], admin=True)},
    "/v1/admin/bookings/{id}/cancel": {"post": op("admin", "Cancel (staff)", [P_ID, NOTIFY, q("scope", {**S, "enum": ["following"]}, desc="this and all following dates of a series")],
        resp=ok({"oneOf": [ref("Booking"), ref("SeriesResult")]}, desc="the booking; with scope=following a SeriesResult"), admin=True)},
    "/v1/admin/bookings/{id}/confirm": {"post": op("admin", "Confirm a requested booking", [P_ID, NOTIFY], resp=ok(ref("Booking")), admin=True)},
    "/v1/push/key": {"get": op("public", "The VAPID public key browsers subscribe to push notifications with", [], resp=ok(obj({"publicKey": S})))},
    "/v1/admin/venues/{venue}/push": {
        "post": op("admin", "Get push notifications on this device for the venue's new online bookings and guests' cancellations (signed-in team members, not API keys)", [P_VENUE],
            json_body(obj({"endpoint": {**S, "description": "the PushSubscription's endpoint; only known push services"}, "p256dh": S, "auth": S, "lang": {**S, "enum": ["en", "de"]}})),
            ok(obj({"subscribed": B}), "201"), admin=True),
        "delete": op("admin", "Stop push notifications on this device", [P_VENUE], json_body(obj({"endpoint": S})), resp={"204": {"description": "stopped"}}, admin=True)},
    "/v1/admin/bookings/{id}/history": {"get": op("admin", "Who did what on a booking, oldest first", [P_ID],
        resp=ok(obj({"history": arr(obj({"id": S, "at": DT, "actor": {**S, "description": "the person's email, \"API key …\", \"guest\", \"demo\" or \"system\""},
            "action": {**S, "enum": ["created", "booked_online", "changed", "cancelled", "declined", "confirmed", "paid", "transfer_chosen", "transfer_received", "transfer_missed", "fields", "no_show", "no_show_undone"]},
            "detail": {**S, "description": "JSON: the booking after the change (date, start, end, guests, status), no guest data"}}))})), admin=True)},
    "/v1/admin/bookings/{id}/transfer-received": {"post": op("admin", "Mark a bank transfer as received: the booking is confirmed", [P_ID, NOTIFY], resp=ok(ref("Booking")), admin=True,
        desc="409 wrong_state unless the booking awaits a transfer.")},
    "/v1/admin/bookings/{id}/decline": {"post": op("admin", "Decline a requested booking (the guest gets the declined email)", [P_ID, NOTIFY], resp=ok(ref("Booking")), admin=True,
        desc="409 wrong_state unless the booking is a request.")},
    "/v1/admin/bookings/{id}/stage": {"post": op("admin", "Mark a no-show (\"no_show\"), or \"\" to undo it", [P_ID],
        json_body(obj({"stage": {**S, "enum": ["", "no_show"]}}, ["stage"])), ok(ref("Booking")), admin=True,
        desc="Confirmed bookings only, once they started (409 wrong_state otherwise).")},
    "/v1/admin/bookings/{id}/fields": {"put": op("admin", "Set the answers to the venue's booking fields (staff: all fields, none required)", [P_ID],
        json_body(obj({"fields": ref("FieldValues")}, ["fields"])), ok(ref("Booking")), admin=True)},
    "/v1/admin/bookings/{id}/change": {"post": op("admin", "Change or move a booking (staff)", [P_ID, NOTIFY, q("scope", {**S, "enum": ["following"]})],
        json_body(ref("ChangeRequest")), ok({"oneOf": [ref("Booking"), ref("SeriesResult")]}, desc="the booking; with scope=following a SeriesResult"), admin=True)},
    "/v1/admin/bookings/{id}/attachments": {
        "get": op("admin", "Files kept with a booking", [P_ID], resp=ok(obj({"attachments": arr(ref("Attachment"))})), admin=True),
        "post": op("admin", "Attach a file (max 20 MB; PDF, pictures, office documents, text)", [P_ID],
            {"required": True, "content": {"multipart/form-data": {"schema": obj({"file": {"type": "string", "format": "binary"}}, ["file"])}}},
            ok(ref("Attachment"), "201"), admin=True, desc="415 file_type for other types (also when the content doesn't match the name); 413 when too large; at most 20 files per booking."),
    },
    "/v1/admin/bookings/{id}/attachments/{att}": {
        "get": op("admin", "Download a file (always as an attachment)", [P_ID, P_ATT],
            resp={"200": {"description": "the file", "content": {"application/octet-stream": {"schema": {"type": "string", "format": "binary"}}}}}, admin=True),
        "delete": op("admin", "Delete a file", [P_ID, P_ATT], admin=True),
    },
    "/v1/platform/venues": {"get": op("platform", "All venues with plan and owners (superusers)",
        resp=ok(obj({"venues": arr(obj({"id": S, "name": S, "plan": {**S, "enum": ["trial", "paid"]}, "trialEnds": DT, "owners": arr(S), "members": I, "timeZone": S, "demo": {**B, "description": "the website's demo venue"}}))})), admin=True)},
    "/v1/platform/venues/{venue}/plan": {"put": op("platform", "Set a venue's plan (superusers)", [P_VENUE],
        json_body(obj({"plan": {**S, "enum": ["trial", "paid"]}, "trialEnds": DT,
            "trialEndDate": {**DATE, "description": "last day of the trial (venue time); the trial runs to its end"}}, ["plan"])),
        ok(obj({"id": S, "plan": S, "trial_ends": DT, "updated_at": DT})), admin=True, desc="Emails to guests and teams are sent only on paid.")},
    "/v1/demo/login": {"post": op("site", "Sign in to try the app (confirmed waiting-list address and the emailed password)",
        body=json_body(obj({"email": S, "password": S}, ["email", "password"])),
        resp=ok(obj({"token": {**S, "description": "bearer token for this session"}, "venue": {**S, "description": "the session's own copy of the demo venue"}, "expiresAt": DT})),
        desc="Each sign-in gets a fresh copy of the demo venue (the previous one is deleted). The token reaches only that venue, as its admin, and not the team, API keys, backups or GDPR routes. 401 wrong email or password, 429 too many tries, 503 busy.")},
    "/v1/demo/logout": {"post": op("site", "End a demo session: its copy of the demo venue is deleted", admin=True)},
    "/v1/demo/question": {"post": op("site", "Ask us! A question from someone trying the app (demo session only)",
        body=json_body(obj({"message": {**S, "maxLength": 2000}, "page": {**S, "description": "where in the app (route)"}, "lang": {**S, "enum": ["en", "de"]}}, ["message"])),
        resp={"202": {"description": "received"}}, admin=True, desc="At most 5 per hour. Kept for the platform's superusers (and emailed to QUESTIONS_TO if set), deleted after a year.")},
    "/v1/platform/questions": {"get": op("platform", "Questions from people trying the app, newest first (superusers)",
        resp=ok(obj({"questions": arr(obj({"id": S, "email": S, "message": S, "page": S, "lang": S, "created_at": DT, "answered_at": DT}))})), admin=True)},
    "/v1/platform/questions/{id}/answered": {"post": op("platform", "Mark a question answered (superusers)", [P_ID], admin=True)},
    "/v1/platform/questions/{id}": {"delete": op("platform", "Delete a question (superusers)", [P_ID], admin=True)},
    "/v1/waitlist": {"post": op("site", "Join the waiting list (double opt-in: an email with a confirmation link follows)",
        body=json_body(obj({"email": S, "lang": {**S, "enum": ["en", "de"]}, "kind": {**S, "enum": ["bowling", "minigolf", "activity", "party", "restaurant", "other"]},
                            "source": {**S, "description": "the page of the form"}, "website": {**S, "description": "leave empty"}}, ["email"])),
        resp=ok(obj({"status": S}), "202", "check your inbox (the same answer whether or not the address was on the list)"),
        desc="invalid_email (400); 5 sign-ups per address and 10 minutes, 30 per network and hour (429); unavailable (503) when the hourly email budget is used up. At most 3 confirmation emails per address and day.")},
    "/v1/waitlist/confirm": {"post": op("site", "Confirm a waiting-list sign-up with the link's token",
        body=json_body(obj({"token": S}, ["token"])), resp=ok(obj({"status": S, "lang": S})),
        desc="invalid_token (400) when the link is unknown or older than 7 days. A link that already worked answers 200 again; the link before the latest email also works.")},
    "/v1/platform/waitlist/{id}": {"delete": op("platform", "Take an address off the waiting list (superusers)",
        [{"name": "id", "in": "path", "required": True, "schema": S}], admin=True)},
    "/v1/platform/waitlist": {"get": op("platform", "Confirmed waiting-list sign-ups, oldest first (superusers)",
        resp=ok(obj({"entries": arr(obj({"id": S, "email": S, "lang": S, "kind": S, "source": S, "consent": S,
                                         "confirmed_at": DT, "created_at": DT}))})), admin=True)},
    "/v1/platform/users": {"get": op("platform", "Accounts with their venues (superusers)", [q("q", S), q("page", I)],
        resp=ok(obj({"users": arr(obj({"id": S, "email": S, "createdAt": DT, "confirmedAt": DT, "lastSignIn": DT, "suspended": B, "super": B,
                                          "venues": arr(ref("MyVenue"))})), "total": I, "page": I})), admin=True)},
    "/v1/platform/users/{user}/suspend": {"post": op("platform", "Suspend or unsuspend an account (superusers)", [P_USER],
        json_body(obj({"suspended": B}, ["suspended"])), ok(obj({"id": S, "suspended": B})), admin=True,
        desc="Suspension blocks sign-ins and ends sessions. 409 for superusers.")},
    "/v1/platform/messages": {"post": op("platform", "Email a message to accounts or to a venue's team (superusers)",
        body=json_body(obj({"userIds": arr(S), "venueId": S, "subject": S, "message": S, "lang": {**S, "enum": ["en", "de"]}}, ["subject", "message"])),
        resp=ok(obj({"sent": I, "failed": I})), admin=True, desc="Either userIds (at most 100) or venueId.")},
    "/v1/platform/emails": {
        "get": op("platform", "The platform's email texts (superusers)", resp=ok(ref("PlatformEmails")), admin=True),
        "put": op("platform", "Save the platform's email texts (superusers)", body=json_body(obj({"templates": {"type": "object", "additionalProperties": ref("EmailTemplate")}})),
            resp=ok(ref("PlatformEmails")), admin=True, desc="Kinds: platform_welcome, platform_trial_ending, platform_member_added, platform_invite, platform_message."),
    },
    "/v1/platform/emails/preview": {"post": op("platform", "Render a platform email with example data", body=json_body(ref("EmailDraft")),
        resp=ok(obj({"subject": S, "html": S, "text": S})), admin=True)},
    "/v1/platform/emails/test": {"post": op("platform", "Send a platform test email to yourself", body=json_body(ref("EmailDraft")),
        resp=ok(obj({"to": S})), admin=True)},
    "/v1/admin/venues/{venue}/emails/defaults": {"get": op("admin", "Email kinds, placeholders and the default texts", [P_VENUE],
        resp=ok(obj({"kinds": arr(S), "langs": arr(S), "placeholders": arr(S), "offByDefault": arr(S),
                     "defaults": {"type": "object", "description": "language → kind → {subject, body}"}})), admin=True)},
    "/v1/admin/venues/{venue}/emails/preview": {"post": op("admin", "Render an email for an example booking", [P_VENUE],
        json_body(ref("EmailDraft")), ok(obj({"subject": S, "html": S, "text": S})), admin=True,
        desc="template (optional) previews unsaved text.")},
    "/v1/admin/venues/{venue}/email-image": {"put": op("admin", "Upload a logo or banner for the venue's emails", [P_VENUE],
        {"required": True, "content": {"image/png": {"schema": {**S, "format": "binary"}}, "image/jpeg": {"schema": {**S, "format": "binary"}}, "image/gif": {"schema": {**S, "format": "binary"}}}},
        ok(obj({"image": S, "width": I, "height": I})), admin=True,
        desc="The body is the image (PNG, JPEG or GIF, at most 5 MB and 4000 × 4000 px). ?for=logo or banner: it is scaled down to 480 × 160 or 1120 × 800 px (never up) and encoded again. Put the returned name into emails.look.image. 413 too_large, 400 not_an_image / image_size, 429 after 20 uploads in an hour, 409 too_many_images at 50 images per venue.")},
    "/v1/venues/{venue}/email-image/{name}": {"get": op("widget", "An email image (public, cached for good)", [P_VENUE, {"name": "name", "in": "path", "required": True, "schema": S}],
        resp={"200": {"description": "the image", "content": {"image/png": {"schema": {**S, "format": "binary"}}}}})},
    "/v1/admin/venues/{venue}/emails/test": {"post": op("admin", "Send a test email for an example booking to yourself", [P_VENUE],
        json_body(ref("EmailDraft")), ok(obj({"to": S})), admin=True, desc="502 email_failed when the provider refuses it.")},
    "/v1/admin/bookings/{id}/emails": {
        "get": op("admin", "A booking's emails and the ones that can be sent again", [P_ID],
            resp=ok(obj({"emails": arr(ref("Email")), "resendable": arr(S)})), admin=True),
        "post": op("admin", "Send a guest email again", [P_ID], json_body(obj({"kind": S}, ["kind"])), ok(ref("Email")), admin=True,
            desc="409 wrong_state when the email doesn't fit the booking's state, 409 email_off when it is switched off, 402 plan_required on a trial, 429 email_limit when the venue (500 a day) or the booking (10 a day) reached its limit."),
    },
    "/v1/admin/bookings/{id}/restore": {"post": op("admin", "Restore a cancelled future booking", [P_ID], resp=ok(ref("Booking")), admin=True)},
}

# CentralPlanner-compatible endpoints (cpcompat.go)
CP = [("get", "/api/check_connection", "Check the API key (view)"),
      ("get", "/api/me", "The venue as a CentralPlanner account (view)"),
      ("get", "/api/availabilities", "Bookable slots per area for people_count on date, or date_from to date_to (at most 14 days, a year ahead); optional area_id (view)"),
      ("post", "/api/reservations", "Book a slot from availabilities, validated like the widget; 422 when it is gone (book). contact.mail is required; areas with a deposit or several guest categories can't be booked here (422, and availabilities leave them out); custom_fields set booking fields (contact fields are ignored). Body {reservation: {start, area_id, people_count, note, skip_confirmation_mail, newsletter_opt_in, custom_fields, contact: {first, last, mail, phone}}}"),
      ("get", "/api/bookings", "Bookings of a date (default: the next 30 days); perpage (≤250), page, order (start-asc, created_at-desc …), includes (contact area tables custom_fields, or all) (view)"),
      ("get", "/api/bookings/count", "Number of bookings (date optional) (view)"),
      ("get", "/api/bookings/{id}", "One booking (view)"),
      ("post", "/api/bookings", "Book for a contact as staff do in the admin (no online lead time; deposits are collected on site). Top-level body as in CentralPlanner: type (SingleBooking or RecurringBooking), contact_id, area_id, date, hour, minute, number_guests, duration (default: the area's), note, table_ids, send_confirmation (email the guest; default no), custom_fields; RecurringBooking also recurring_spacing (d-N, w-N, m-N, e-N, last) and recurring_last_date, and answers with the first date plus recurring_failed_dates (book)"),
      ("put", "/api/bookings/{id}", "Change a booking: only the fields given (date, hour, minute, duration, number_guests, table_ids, note, contact_id, custom_fields: upsert by custom_field_type_id, a blank name removes, [] or null removes all). send_confirmation emails the guest when the time, size or contact changed. The area can't change here (book the other area and cancel) (book)"),
      ("delete", "/api/bookings/{id}", "Cancel a booking (book)"),
      ("get", "/api/areas", "Offers as areas (view)"), ("get", "/api/areas/{id}", "One area with its tables (view)"),
      ("post", "/api/areas", "Create an area: an offer booked by seats with its own kind of table (no price; set prices in the admin). Body {area: {name, position, default_duration (15-minute steps), max_slots (most guests), color, online_status}} (admin)"),
      ("put", "/api/areas/{id}", "Change an area: only the fields given (admin)"),
      ("delete", "/api/areas/{id}", "Delete an area, and its kind of table with its tables when no other area books them; 422 while it has bookings that haven't ended (admin)"),
      ("get", "/api/tables", "Resources as tables (view)"), ("get", "/api/tables/{id}", "One table (view)"),
      ("post", "/api/tables", "Add a table to an area (to the kind of resource it books). Body {table: {area_id, name, people_count, position, online_status}} (admin)"),
      ("put", "/api/tables/{id}", "Change a table: only the fields given; moving it to an area with another kind of table only without future bookings (admin)"),
      ("delete", "/api/tables/{id}", "Delete a table; 422 while it has future bookings (admin)"),
      ("get", "/api/contacts", "Guests as contacts; only_with_mail, only_with_newsletter (book)"),
      ("get", "/api/contacts/search", "Search by last, first, mail, phone, company (book)"),
      ("get", "/api/contacts/count", "Number of contacts (book)"), ("get", "/api/contacts/{id}", "One contact (book)"),
      ("post", "/api/contacts", "Create a contact (book). Body {contact: {title, first, last, note, phone, phone2, mail, company, street, zip, city, newsletter, custom_fields}}; also tags (names) or tag_ids. 422 with contact_id when a contact with this mail or phone exists. newsletter subscribed records a consent the integration reports as confirmed (refused for an address that unsubscribed here); unsubscribed withdraws it"),
      ("put", "/api/contacts/{id}", "Change a contact: only the fields given (book); same body as POST"),
      ("delete", "/api/contacts/{id}", "Erase a contact, as Forget in the admin; 422 while they have bookings that haven't ended (admin)"),
      ("get", "/api/tags", "Guest tags (book)"), ("get", "/api/tags/search", "Tags by name (book)"), ("get", "/api/tags/{id}", "One tag (book)"),
      ("post", "/api/tags", "Create a tag, kept even while no guest has it. Body {tag: {name}} (book)"),
      ("put", "/api/tags/{id}", "Rename a tag on every guest; the id changes with the name. Body {tag: {name}} (book)"),
      ("delete", "/api/tags/{id}", "Delete a tag from every guest (book)"),
      ("get", "/api/custom_field_types", "The venue's own fields (view)"), ("get", "/api/custom_field_types/{id}", "One field (view)")]
for m, pth, summ in CP:
    o = {"tags": ["centralplanner"], "summary": summ, "security": [{"cpKey": []}, {"cpKeyQuery": []}],
         "responses": {"200": {"description": "CentralPlanner-shaped JSON"}, "default": {"description": "error: {\"error\", \"description\"}"}}}
    if "{id}" in pth:
        o["parameters"] = [{"name": "id", "in": "path", "required": True, "schema": S}]
    paths.setdefault(pth, {})[m] = o

DESCRIPTION = """Reservation API: availability and booking for the widget, guest manage links, and the venue admin.

## Conventions

| | Format |
|---|---|
| **Times** | RFC 3339 with offset, e.g. `2026-12-05T16:00:00+01:00` |
| **Dates** | the venue's business dates, `YYYY-MM-DD` (a 00:30 start can belong to the day before) |
| **Money** | euro cents (`1250` = €12.50) |
| **Errors** | JSON `{"error": "<code>"}`; the codes are listed in the `Error` schema |

## Webhooks

A venue's admins register endpoints in **Settings → API**, or with `/v1/admin/venues/{venue}/webhooks`.

### Events

| Event | When |
|---|---|
| `booking.created` | a booking was made |
| `booking.confirmed` | a request was confirmed |
| `booking.changed` | time, guests or resources changed |
| `booking.cancelled` | the booking was cancelled |
| `booking.paid` | the deposit was paid |

Each event is a JSON `POST` (schema `WebhookEvent`). Events can arrive out of order: `data.booking` is always the current state.

### Signature (Standard Webhooks)

Headers: `webhook-id`, `webhook-timestamp` (Unix seconds), `webhook-signature`.

```
key       = base64-decode(secret without the "whsec_" prefix)
signature = "v1," + base64(HMAC-SHA256(key, id + "." + timestamp + "." + body))
```

On your side:

1. Verify the signature against the raw body.
2. Reject old timestamps (e.g. older than 5 minutes).
3. Use `webhook-id` to drop repeats: a delivery can arrive twice.

### Delivery

- Endpoints must be **https** on port 443 or 8443.
- Answer **2xx within 10 seconds**.
- Anything else is retried after 1 min, 5 min, 30 min, 2 h, 6 h and 12 h, then given up.
"""

spec = {
    "openapi": "3.1.0",
    "info": {"title": "{{PRODUCT_NAME}} API", "version": "1",
             "description": DESCRIPTION},
    "servers": [{"url": "/"}],
    "tags": [{"name": "widget"}, {"name": "guest"}, {"name": "admin"}, {"name": "system"}, {"name": "centralplanner", "description": "Migration aid: endpoints shaped like CentralPlanner's API v1, so existing integrations keep working. Key in x-api-key (or apikey). Areas = offers, tables = resources, contacts = guests (id = guest key), tags = guest tags; ids are strings. Every endpoint of CentralPlanner's API v1 is here: areas, tables, contacts, tags and bookings can be created, changed and deleted; ids are strings, and numbers are accepted in bodies. DELETE /api/bookings/{id}?notify=0 cancels without emailing the guest."}],
    "paths": paths,
    "components": {"schemas": schemas, "securitySchemes": {"cpKey": {"type": "apiKey", "in": "header", "name": "x-api-key", "description": "a venue API key (vk_…), CentralPlanner-compatible endpoints only"},
    "cpKeyQuery": {"type": "apiKey", "in": "query", "name": "apikey", "description": "the same in the query (as CentralPlanner allows; the header is better: URLs end up in logs)"}, "admin": {"type": "http", "scheme": "bearer", "description": "A team member's access token (Eurobase Auth), or a venue API key (vk_…) for integrations. "
    "Team members and API keys have one of three access levels for a venue: view (day plan and bookings, read only), book (also book, change and cancel; blocks, guests, attachments, emails) "
    "and admin (also settings, backups, GDPR export and delete). Each operation names the level it needs (Access, x-access). "
    "A key belongs to one venue and acts with its level, but never manages the team, API keys or backups, never exports or erases guest data, never changes the manage link address and never sends test emails: that takes a signed-in admin (x-person-only). "
    "600 requests a minute per key; repeated invalid keys from one address get 429. "
    "Create keys in the admin under Settings → API keys."}}},
}
# each admin operation says the access level it needs, read from the routes
import re
api_go = open(os.path.join(os.path.dirname(__file__), "..", "internal", "httpapi", "api.go")).read()
LEVEL = {"view": "view", "book": "book", "admin": "admin", "person": "admin, signed-in person only (API keys cannot)",
         "bookPerson": "book, signed-in person only (API keys cannot)", "viewPerson": "view, signed-in person only (API keys cannot)"}
admin_routes = re.findall(r'HandleFunc\("\w+ /v1/admin/[^"]+"', api_go)
levelled = re.findall(r'HandleFunc\("(\w+) (/v1/admin/[^"]+)", a\.(view|book|admin|person|bookPerson|viewPerson)\(', api_go)
if len(levelled) != len(admin_routes):
    raise SystemExit("every /v1/admin route needs a.view, a.book, a.admin, a.person, a.bookPerson or a.viewPerson")
for method, path, wrap in levelled:
    o = paths.get(path, {}).get(method.lower())
    if o is None:
        raise SystemExit(f"api.go route {method} {path} is not documented")
    o["x-access"] = {"person": "admin", "bookPerson": "book"}.get(wrap, wrap)
    if wrap in ("person", "bookPerson"):
        o["x-person-only"] = True
    o["description"] = ("Access: " + LEVEL[wrap] + ". " + o.get("description", "")).strip()
out = os.path.join(os.path.dirname(__file__), "..", "internal", "httpapi", "openapi.json")
with open(out, "w") as f:
    json.dump(spec, f, indent=1, ensure_ascii=False)
    f.write("\n")
