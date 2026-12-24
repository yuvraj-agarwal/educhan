// The mutual reveal: two badge holders in one thread, each agreeing to show the
// other a name, a college email address, or both. app.js draws a thread and
// hands it here (drawReveals); everything the reveal adds to the page, and
// everything it keeps in this browser, is in this file.
//
// What each person shows is sealed by the server to a key pair this browser
// made for the thread, so the private half has to be kept here for as long as
// there is something to read with it. It is kept in localStorage, one entry a
// thread, beside the random token that finds this browser's own requests. The
// credential goes with the three steps the other person relies on (open, ask,
// agree) and never with a look at the thread.

const TOKEN_HEADER = "X-Educhan-Reveal";
const STORAGE_PREFIX = "educhan:reveal:";
// Bound into every seal. The server's copy is revealSealInfo in reveal.go.
const SEAL_INFO = "educhan reveal v1";
const PUBLIC_KEY_LENGTH = 65;
const NONCE_LENGTH = 12;

const CURVE = { name: "ECDH", namedCurve: "P-256" };

// What a reveal shows, by the server's word for it.
const SHOWS = {
  name: { yours: "your name", each: "their name", swap: "names" },
  address: { yours: "your college email address", each: "their college email address", swap: "college email addresses" },
  both: {
    yours: "your name and college email address",
    each: "their name and college email address",
    swap: "names and college email addresses",
  },
};

// What this module needs of app.js, given once at start-up (connectReveals).
let app = null;
// The thread on screen, or null when it has nothing to do with reveals.
let page = null;
// Counts the times the browser was forgotten. A step on its way when it
// changes keeps nothing of its answer.
let forgets = 0;

export function connectReveals(helpers) {
  app = helpers;
  // In the capture phase, ahead of app.js's own listener on the same element,
  // which takes every form it sees for a post.
  app.main.addEventListener(
    "submit",
    (event) => {
      const form = event.target;
      if (!form.matches("form[data-reveal-step]")) return;
      event.preventDefault();
      event.stopPropagation();
      submitStep(form);
    },
    true
  );
  app.main.addEventListener("click", (event) => {
    const button = event.target.closest("button[data-reveal]");
    if (button) pressed(button);
  });
  // What is typed is kept for a redraw of the same thread, in memory only. The
  // box that says how old somebody is, is not: it is ticked each time.
  app.main.addEventListener("input", (event) => {
    const field = event.target;
    const form = field.closest("form[data-reveal-step]");
    if (!page || !form) return;
    if (field.type !== "checkbox") page.typed.set(field.id, field.value);
    // Whatever the form was refused for is being put right.
    field.removeAttribute("aria-invalid");
    form.querySelector(".reveal-refused").hidden = true;
  });
  // Another tab took a step in this thread, or forgot the browser.
  window.addEventListener("storage", (event) => {
    if (page && live(page) && (event.key === storageKey(page) || event.key === null)) {
      page.entry = readEntry(page);
      page.opened.clear();
      refresh(page);
    }
  });
}

// forgetReveals drops what the page holds about reveals: what was shown, what
// was typed, and any step on its way. With stored, it also removes every key
// and token this browser keeps, in whatever thread they are for.
export function forgetReveals({ stored = false } = {}) {
  forgets += 1;
  if (stored) {
    try {
      const keys = Array.from({ length: localStorage.length }, (_, i) => localStorage.key(i));
      for (const key of keys) {
        if (key && key.startsWith(STORAGE_PREFIX)) localStorage.removeItem(key);
      }
    } catch {
      // Nothing was stored, so nothing needs removing.
    }
  }
  if (page) {
    page.section.remove();
    drawNote(null);
    page = null;
  }
  clearMarks();
}

// live says whether p is still the thread on screen. The page can be another
// by the time an answer arrives, and nothing is drawn there for this one.
function live(p) {
  return page === p && p.section.isConnected;
}

// drawReveals adds what a thread just drawn needs: a mark on the posts of
// people open to a reveal, and the section under the reply form. detail is the
// server's answer for the thread, which says who is open to every reader alike.
// before is the thread that was on screen until now, if one was: a reader whose
// thread is only drawn again keeps what they had typed.
export function drawReveals(detail, before) {
  const again = before && before.no === detail.no && before.board.slug === detail.board.slug;
  const typed = again && page ? page.typed : new Map();
  page = null;
  if (!detail.reveal) return;

  const p = {
    slug: detail.board.slug,
    no: detail.no,
    posts: detail.posts,
    open: detail.reveal.open,
    closed: Boolean(detail.archived_at || detail.locked),
    path: `/api/boards/${encodeURIComponent(detail.board.slug)}/threads/${detail.no}/reveal`,
    section: document.createElement("section"),
    entry: null,
    // Whether the entry was made with the badge held now (settle).
    current: false,
    // The server's answer about this browser's reveals, and what it could
    // open of what was shown to it, by poster ID.
    state: null,
    opened: new Map(),
    typed,
    // The name the reader was last shown where to get help over (offerHelp).
    helped: "",
    // The ID whose ask form is open, and what is open of what was revealed.
    asking: "",
    unfolded: new Set(),
    said: "",
    problem: "",
    busy: false,
  };
  p.entry = readEntry(p);
  markPosts(p);
  const badge = app.heldBadge();
  if (!p.entry && (p.closed || (!badge && p.open.length === 0))) return;

  p.section.className = "reveal";
  p.section.id = "reveal";
  p.section.setAttribute("aria-labelledby", "reveal-title");
  app.main.append(p.section);
  page = p;
  draw(p);
  if (p.entry) refresh(p);
}

/* What is kept in this browser ---------------------------------------------- */

function storageKey(p) {
  return `${STORAGE_PREFIX}${p.slug}/${p.no}`;
}

// readEntry is this browser's place in the thread's reveals: the token that
// finds it, the private key, and which badge it was made with.
function readEntry(p) {
  try {
    const entry = JSON.parse(app.storageGet(storageKey(p)));
    return entry && entry.token && entry.key && entry.badge ? entry : null;
  } catch {
    return null;
  }
}

// badgeTag tells one credential from another without keeping it a second time.
async function badgeTag(badge) {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(badge.token));
  return base64(digest);
}

async function makeEntry(badge) {
  const pair = await crypto.subtle.generateKey(CURVE, true, ["deriveBits"]);
  const token = base64(crypto.getRandomValues(new Uint8Array(16)))
    .replace(/\+/g, "-")
    .replace(/\//g, "_")
    .replace(/=+$/, "");
  return { token, key: await crypto.subtle.exportKey("jwk", pair.privateKey), badge: await badgeTag(badge) };
}

function base64(buffer) {
  return btoa(String.fromCharCode(...new Uint8Array(buffer)));
}

function unbase64(text) {
  return Uint8Array.from(atob(text.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
}

// publicKey is the half of an entry's key the server seals to: the point,
// uncompressed.
function publicKey(entry) {
  const point = new Uint8Array(PUBLIC_KEY_LENGTH);
  point[0] = 4;
  point.set(unbase64(entry.key.x), 1);
  point.set(unbase64(entry.key.y), 33);
  return point;
}

// unseal opens what one person showed this browser, as sealReveal in reveal.go
// sealed it.
async function unseal(p, entry, from, sealed) {
  const bytes = unbase64(sealed);
  const theirs = bytes.slice(0, PUBLIC_KEY_LENGTH);
  const nonce = bytes.slice(PUBLIC_KEY_LENGTH, PUBLIC_KEY_LENGTH + NONCE_LENGTH);
  const body = bytes.slice(PUBLIC_KEY_LENGTH + NONCE_LENGTH);
  const mine = publicKey(entry);
  const text = new TextEncoder();

  const shared = await crypto.subtle.deriveBits(
    { name: "ECDH", public: await crypto.subtle.importKey("raw", theirs, CURVE, false, []) },
    await crypto.subtle.importKey("jwk", entry.key, CURVE, false, ["deriveBits"]),
    256
  );
  const salt = new Uint8Array(PUBLIC_KEY_LENGTH * 2);
  salt.set(theirs, 0);
  salt.set(mine, PUBLIC_KEY_LENGTH);
  const key = await crypto.subtle.deriveKey(
    { name: "HKDF", hash: "SHA-256", salt, info: text.encode(SEAL_INFO) },
    await crypto.subtle.importKey("raw", shared, "HKDF", false, ["deriveKey"]),
    { name: "AES-GCM", length: 256 },
    false,
    ["decrypt"]
  );
  const place = [SEAL_INFO, p.slug, p.no, from, p.state.poster_id].join("\n");
  const plain = await crypto.subtle.decrypt({ name: "AES-GCM", iv: nonce, additionalData: text.encode(place) }, key, body);
  return JSON.parse(new TextDecoder().decode(plain));
}

/* Talking to the server ------------------------------------------------------ */

// settle takes the server's answer about this browser's reveals into the page:
// it opens what was shown, and notes whether the badge held now is the one the
// answer is about.
async function settle(p, state) {
  p.state = state;
  const badge = app.heldBadge();
  p.current = Boolean(badge && p.entry && p.entry.badge === (await badgeTag(badge)));
  for (const shown of state.revealed) {
    if (!shown.sealed || p.opened.has(shown.poster_id)) continue;
    try {
      p.opened.set(shown.poster_id, await unseal(p, p.entry, shown.poster_id, shown.sealed));
    } catch {
      // Sealed to a key this browser no longer has; the section says so.
      p.opened.set(shown.poster_id, null);
    }
  }
}

// refresh asks the server how this browser's reveals in the thread stand. The
// token goes with it and nothing else.
async function refresh(p) {
  const at = forgets;
  const entry = p.entry;
  const gone = () => at !== forgets || !live(p) || p.entry !== entry;
  if (!entry) {
    p.state = null;
    p.current = false;
    p.opened.clear();
    draw(p);
    return;
  }
  try {
    const state = await app.api(p.path, { headers: { [TOKEN_HEADER]: entry.token } });
    if (gone()) return;
    await settle(p, state);
    if (gone()) return;
    p.problem = "";
  } catch (err) {
    if (gone()) return;
    if (err.status === 404) {
      // The server has no such place: the step that would have made it never
      // arrived, or a moderator took the thread down.
      app.storageRemove(storageKey(p));
      p.entry = null;
      p.state = null;
      p.current = false;
    } else {
      p.problem = "Couldn't load your reveals in this thread.";
    }
  }
  draw(p);
}

// send takes one step. The three that show somebody something carry the
// credential, and need a place in the thread (an entry), which the first of
// them makes; it is stored before the step goes, because an answer that never
// arrives may still have been a yes.
async function send(p, step, body, badge) {
  if (!badge) {
    return app.api(`${p.path}/${step}`, {
      method: "POST",
      headers: { [TOKEN_HEADER]: p.entry.token },
      body: body && JSON.stringify(body),
    });
  }

  const at = forgets;
  // Read again, since another tab may have made one, or a newer badge.
  const before = readEntry(p);
  const tag = await badgeTag(badge);
  let entry = before && before.badge === tag ? before : null;
  for (let attempt = 0; ; attempt += 1) {
    const fresh = !entry;
    if (fresh) {
      entry = await makeEntry(badge);
      if (at !== forgets) return null;
      if (!app.storageKeep(storageKey(p), JSON.stringify(entry))) {
        throw new Error("This browser isn't keeping data for this site, so it couldn't open what you would be shown.");
      }
    }
    try {
      const answer = await app.withBadge(badge, `${p.path}/${step}`, {
        method: "POST",
        headers: { [TOKEN_HEADER]: entry.token },
        body: JSON.stringify(step === "agree" ? body : { ...body, key: base64(publicKey(entry)) }),
      });
      if (at !== forgets) return null;
      if (fresh) p.opened.clear();
      p.entry = entry;
      return answer;
    } catch (err) {
      if (at !== forgets) return null;
      // Refused for certain, so the place just made for it was never taken:
      // what was here before, if anything, still stands.
      if (fresh && err.status) {
        if (before) app.storageKeep(storageKey(p), JSON.stringify(before));
        else app.storageRemove(storageKey(p));
      }
      if (attempt === 0 && err.payload && err.payload.reveal === "token") {
        entry = null;
        continue;
      }
      throw err;
    }
  }
}

const SAID = {
  open: "You're open to a reveal. Badge holders in this thread can now ask you.",
  close: "Nobody new can ask you now.",
  ask: "Asked. What you typed stays sealed until they agree.",
  withdraw: "Request withdrawn. What you typed for it was not shown to them.",
  agree: "You have both agreed. Each of you can now see what the other showed.",
  decline: "Declined. They aren't told: to them it looks like no answer.",
};

// The field a refusal is about, by the server's word for the refusal.
const REFUSED_FIELDS = { name: "name", support: "name", address: "address" };

// take runs one step from the page and draws what came of it. where is the
// form it was pressed in, or null for a step that is only a button.
async function take(p, step, body, badge, where) {
  if (p.busy) return;
  p.busy = true;
  // What the last step said is taken down before this one is on its way.
  p.said = "";
  for (const line of p.section.querySelectorAll("#reveal-said, .reveal-refused")) line.hidden = true;
  for (const button of p.section.querySelectorAll("button")) button.disabled = true;
  const at = forgets;
  let failed = null;
  try {
    const answer = await send(p, step, body, badge);
    if (at !== forgets) return;
    if (live(p)) await settle(p, answer);
  } catch (err) {
    failed = err;
  }
  p.busy = false;
  if (at !== forgets) return;
  const reason = (failed && failed.payload) || {};
  if (reason.credential === "expired" || reason.credential === "revoked") app.badgeRefused(badge, reason.credential);
  if (!live(p)) return;

  if (failed) {
    if (["asked_you", "gone", "agreed", "changed", "not_open"].includes(reason.reveal)) {
      // The page is behind the server, and is brought up to date under the
      // refusal that says so.
      await catchUp(p);
    }
    // A step with no answer may have been taken all the same, with the place
    // made for it: it is there to look with next time.
    p.entry = readEntry(p);
    if (at !== forgets || !live(p)) return;
    draw(p);
    refuse(p, where && where.id, refusal(failed), REFUSED_FIELDS[reason.reveal]);
    if (reason.reveal === "support") {
      p.helped = body.name;
      offerHelp(p);
    }
    return;
  }

  if (step === "open" || step === "close") {
    const others = p.open.filter((o) => o.poster_id !== p.state.poster_id);
    p.open = p.state.shows ? [...others, { poster_id: p.state.poster_id, shows: p.state.shows }] : others;
    markPosts(p);
  }
  if (where) {
    for (const field of where.querySelectorAll("[id]")) p.typed.delete(field.id);
  }
  if (step === "ask") p.asking = "";
  if (step === "agree") p.unfolded.add(body.to);
  p.said = SAID[step];
  draw(p);
  focusOn(document.getElementById("reveal-said"));
}

// catchUp reads again who is open in the thread, and how this browser's own
// reveals stand.
async function catchUp(p) {
  const at = forgets;
  try {
    const detail = await app.api(p.path.replace(/\/reveal$/, ""));
    if (at !== forgets || !live(p)) return;
    if (detail.reveal) p.open = detail.reveal.open;
    p.posts = detail.posts;
    markPosts(p);
  } catch {
    // The refusal is said either way, over what the page already had.
  }
  if (p.entry) await refresh(p);
}

// refusal words a step that did not go through, for the person who took it.
function refusal(err) {
  if (err.status === 429) {
    const minutes = Math.ceil((Number(err.payload && err.payload.retry_after) || 60) / 60);
    return `That's too many tries for now. Wait ${app.plural(minutes, "minute", "minutes")} and try again.`;
  }
  const said = String(err.message || "That didn't go through");
  return said.charAt(0).toUpperCase() + said.slice(1) + (/[.!?]$/.test(said) ? "" : ".");
}

/* What the reader does ------------------------------------------------------- */

function submitStep(form) {
  const p = page;
  if (!p || p.busy) return;
  const step = form.dataset.revealStep;
  const value = (name) => {
    const field = form.querySelector(`[data-field="${name}"]`);
    return field ? field.value.trim() : "";
  };
  const complain = (name, message) => refuse(p, form.id, message, name);

  // The badge the form was drawn for, and no other: one verified since, here
  // or in another tab, belongs to another ID.
  const badge = app.heldBadge();
  if (!badge || badge.number !== form.dataset.badge) {
    draw(p);
    refuse(p, form.id, "Your badge has changed since this was drawn. Look again before you go on.");
    return;
  }
  const shows = form.dataset.shows || value("shows");
  if (form.querySelector('[data-field="name"]') && !value("name")) {
    complain("name", "Write the name to show.");
    return;
  }
  if (form.querySelector('[data-field="address"]') && !value("address")) {
    complain("address", "Write the address your badge was issued to.");
    return;
  }
  const adult = form.querySelector('[data-field="adult"]');
  if (!adult.checked) {
    complain("adult", "Tick the box to go on. The mutual reveal is only for people aged 18 and over.");
    return;
  }

  const body = { adult: true, shows };
  if (step !== "open") body.to = form.dataset.to;
  if (value("name")) body.name = value("name");
  if (body.name && body.name === p.helped) body.support_seen = true;
  if (value("address")) body.address = value("address");
  take(p, step, body, badge, form);
}

function pressed(button) {
  const p = page;
  const action = button.dataset.reveal;
  if (!p || p.busy) return;
  switch (action) {
    case "go":
      focusOn(document.getElementById("reveal-title"));
      break;
    case "ask": {
      // From the list in the section, or from the mark on somebody's post.
      const to = button.dataset.to;
      const known = p.state && [...p.state.incoming, ...p.state.outgoing, ...p.state.revealed].some((r) => r.poster_id === to);
      p.asking = known || to === ownID(p) ? "" : to;
      draw(p);
      focusOn(document.getElementById(`reveal-ask-${to}-title`) || document.getElementById("reveal-title"));
      break;
    }
    case "cancel":
      p.asking = "";
      draw(p);
      focusOn(document.getElementById("reveal-title"));
      break;
    case "retry":
      refresh(p);
      break;
    case "close":
    case "withdraw":
    case "decline":
      if (p.entry) take(p, action, button.dataset.to ? { to: button.dataset.to } : undefined, null, null);
      break;
  }
}

function focusOn(target) {
  if (!target) return;
  app.showClearOfHeader(target);
  target.focus({ preventScroll: true });
}

// refuse says why a step did not go, in the form it was pressed in, or at the
// top of the section for one that has gone or was only a button. With the name
// of a field it puts the reader back in that field.
function refuse(p, formID, message, name) {
  const form = formID && document.getElementById(formID);
  const line = (form && form.querySelector(".reveal-refused")) || document.getElementById("reveal-refused");
  if (!line) return;
  for (const field of p.section.querySelectorAll("[aria-invalid]")) field.removeAttribute("aria-invalid");
  line.textContent = message;
  line.hidden = false;
  app.showClearOfHeader(line);
  const field = name && form && form.querySelector(`[data-field="${name}"]`);
  if (field) {
    field.setAttribute("aria-invalid", "true");
    field.focus();
  }
}

// offerHelp puts where to get help after the server has read crisis language in
// a name, which it words as it does for a post. It stops nobody: the same name
// sent again goes on (submitStep), since it can be somebody's initials.
function offerHelp(p) {
  for (const line of p.section.querySelectorAll(".reveal-refused")) {
    if (!line.hidden) line.insertAdjacentHTML("beforeend", ' <a href="/faq#faq-help">Here\'s where to get help.</a> If this is just your name, press the button again to go on.');
  }
}

/* Drawing --------------------------------------------------------------------- */

function ownID(p) {
  return p.state ? p.state.poster_id : "";
}

function clearMarks() {
  for (const mark of app.main.querySelectorAll(".reveal-mark")) mark.remove();
}

// markPosts puts the mark of somebody open to a reveal on each of their posts.
// It is a button: pressed, it goes to the section with a request to them
// started, which is the only place to go on from. A thread that takes no more
// requests has none.
function markPosts(p) {
  clearMarks();
  if (p.closed) return;
  const open = new Set(p.open.map((o) => o.poster_id));
  for (const post of p.posts) {
    if (!post.badge || !open.has(post.poster_id)) continue;
    const id = document.querySelector(`#p${post.no} .pid`);
    if (id) {
      id.insertAdjacentHTML(
        "afterend",
        `<button class="badge reveal-mark" type="button" data-reveal="ask" data-to="${app.esc(post.poster_id)}"
           title="Open to a mutual reveal with another badge holder">open to a reveal</button>`
      );
    }
  }
}

// drawNote is the line at the top of the thread that says something is waiting
// further down. It is only ever about this browser's own reveals.
function drawNote(p) {
  const old = document.getElementById("reveal-note");
  if (old) old.remove();
  if (!p || !p.state) return;
  const waiting = p.state.incoming.length;
  const shown = p.state.revealed.filter((r) => r.sealed).length;
  if (!waiting && !shown) return;
  const says = waiting
    ? `${waiting === 1 ? "Someone in this thread has" : `${waiting} people in this thread have`} asked you for a mutual reveal.`
    : `You have ${app.plural(shown, "reveal", "reveals")} in this thread.`;
  const actions = app.main.querySelector(".thread-actions");
  if (actions) {
    actions.insertAdjacentHTML(
      "afterend",
      `<p class="reveal-note" id="reveal-note">${says}
         <button class="link" type="button" data-reveal="go">${waiting ? "Answer below" : "See below"}</button></p>`
    );
  }
}

function draw(p) {
  // What the reader was in the middle of stays under their hands.
  const active = document.activeElement;
  const focused = active && p.section.contains(active) ? active.id : "";
  const caret = focused && active.selectionStart != null ? [active.selectionStart, active.selectionEnd] : null;
  const terms = (box) => [box.id, box.form.dataset.shows, box.form.dataset.badge].join(" ");
  const ticked = new Set(Array.from(p.section.querySelectorAll('input[type="checkbox"]:checked'), terms));

  p.section.innerHTML = sectionHTML(p);
  for (const [id, value] of p.typed) {
    const field = document.getElementById(id);
    if (field) field.value = value;
  }
  // A box stays ticked only over the terms the reader ticked it for.
  for (const box of p.section.querySelectorAll('input[type="checkbox"]')) {
    if (ticked.has(terms(box))) box.checked = true;
  }
  for (const fold of p.section.querySelectorAll("details[data-from]")) {
    fold.addEventListener("toggle", () => {
      if (fold.open) p.unfolded.add(fold.dataset.from);
      else p.unfolded.delete(fold.dataset.from);
    });
  }
  if (focused) {
    const again = document.getElementById(focused);
    if (again) {
      again.focus({ preventScroll: true });
      if (caret && again.setSelectionRange && again.type === "text") again.setSelectionRange(...caret);
    }
  }
  drawNote(p);
}

function sectionHTML(p) {
  const badge = app.heldBadge();
  const state = p.state;
  const parts = [
    `<h2 id="reveal-title" tabindex="-1">Mutual reveal</h2>
     <p class="muted">Two people with a badge can agree to show each other who they are. Neither sees
       anything until both have agreed, and nobody else in the thread sees it at all.
       <a href="/faq#faq-reveal">How it works</a></p>
     <p class="reveal-said" id="reveal-said" role="status" tabindex="-1"${p.said ? "" : " hidden"}>${app.esc(p.said)}</p>
     <p class="reveal-refused" id="reveal-refused" role="alert" hidden></p>`,
  ];
  if (p.problem) {
    parts.push(`<p>${app.esc(p.problem)} <button class="link" type="button" data-reveal="retry">Try again</button></p>`);
  }
  if (!window.isSecureContext || !window.crypto || !crypto.subtle) {
    parts.push(`<p>This needs a secure (https) connection, which this page isn't on.</p>`);
    return parts.join("");
  }

  if (state) {
    if (state.incoming.length) parts.push(...state.incoming.map((r) => incomingHTML(p, r, badge)));
    if (state.revealed.length) parts.push(revealedHTML(p, state.revealed));
    if (state.outgoing.length) parts.push(outgoingHTML(state.outgoing));
  }
  if (p.closed) {
    parts.push(`<p class="muted">This thread takes no new replies, so it takes no new requests either.</p>`);
    return parts.join("");
  }
  if (!badge) {
    parts.push(othersHTML(p, null));
    parts.push(`<p>To take part you need a badge, which is for people aged 18 and over with a college or
      university email address. <a href="/verify">Verify an address</a></p>`);
    return parts.join("");
  }
  // Nobody whose badge says the same as this one's has posted with it here, so
  // this badge certainly hasn't. When somebody has, only the server can say
  // whether it was this badge, and it does when a step is taken.
  if (!p.posts.some((post) => post.badge === badge.label)) {
    parts.push(othersHTML(p, null));
    parts.push(`<p>To take part, first post in this thread with your ${app.badgeHTML(badge.label)} badge.
      People should know what they're answering.</p>`);
    return parts.join("");
  }
  parts.push(othersHTML(p, badge));
  parts.push(doorHTML(p, badge));
  return parts.join("");
}

function who(request) {
  return `<span class="pid">ID: ${app.esc(request.poster_id)}</span>${request.badge ? ` ${app.badgeHTML(request.badge)}` : ""}`;
}

const TICK = {
  open: "I'm 18 or over, and I know everyone reading this thread will see that this ID is open to a reveal.",
  ask: "I'm 18 or over, and I understand that once we both agree this can't be taken back.",
  agree: "I'm 18 or over, and I understand that once we both agree this can't be taken back.",
};

// stepFormHTML is the form for a step that shows somebody something. Its fields
// carry no name, and ask not to be filled in or remembered: a browser that
// offered this name on the next site would undo the point of it.
function stepFormHTML({ step, id, to = "", shows = "", badge, fields, submit, cancel = false }) {
  return `
    <form class="fields" id="${id}" data-reveal-step="${step}" data-to="${app.esc(to)}" data-shows="${app.esc(shows)}"
          data-badge="${app.esc(badge.number)}" autocomplete="off" novalidate>
      ${fields}
      <label class="attest"><input type="checkbox" id="${id}-adult" data-field="adult" /> <span>${TICK[step]}</span></label>
      <p class="reveal-refused" role="alert" hidden></p>
      <div class="actions">
        <button class="btn primary" type="submit">${submit}</button>
        ${cancel ? '<button class="btn subtle" type="button" data-reveal="cancel">Cancel</button>' : ""}
        ${step === "agree" ? `<button class="btn subtle" type="button" data-reveal="decline" data-to="${app.esc(to)}">Decline</button>` : ""}
      </div>
    </form>`;
}

function detailFieldsHTML(id, shows) {
  const fields = [];
  if (shows !== "address") {
    fields.push(`
      <div class="field">
        <label class="label" for="${id}-name">Your name, as they will see it</label>
        <input type="text" id="${id}-name" data-field="name" autocomplete="off" spellcheck="false"
               aria-describedby="${id}-name-hint" />
        <span class="hint" id="${id}-name-hint">educhan can't check a name, and says so beside it.</span>
      </div>`);
  }
  if (shows !== "name") {
    fields.push(`
      <div class="field">
        <label class="label" for="${id}-address">Your college email address</label>
        <input type="email" id="${id}-address" data-field="address" autocomplete="off" autocapitalize="off"
               spellcheck="false" aria-describedby="${id}-address-hint" />
        <span class="hint" id="${id}-address-hint">The one your badge was issued to. It's checked against the badge.</span>
      </div>`);
  }
  return fields.join("");
}

function incomingHTML(p, request, badge) {
  const id = `reveal-agree-${app.esc(request.poster_id)}`;
  const shows = SHOWS[request.shows];
  const intro = `<h3>${who(request)} asked to swap ${shows.swap}</h3>`;
  if (!badge || !p.current) {
    return `<div class="reveal-card">${intro}
      <p>${badge ? "They asked the ID an earlier badge gave you here, not the one you hold now" : "This browser no longer holds the badge they asked"},
        so you can't agree to this one.</p>
      <div class="actions"><button class="btn subtle" type="button" data-reveal="decline"
        data-to="${app.esc(request.poster_id)}">Decline</button></div></div>`;
  }
  return `<div class="reveal-card">${intro}
    <p>If you agree, they see ${shows.yours} and you see ${shows.each}, straight away. If you decline or
      do nothing, they aren't told which. This request ends ${app.timeHTML(request.until)}.</p>
    ${stepFormHTML({
      step: "agree",
      id,
      to: request.poster_id,
      shows: request.shows,
      badge,
      fields: detailFieldsHTML(id, request.shows),
      submit: "Agree and show each other",
    })}</div>`;
}

function revealedHTML(p, revealed) {
  const items = revealed.map((r) => {
    const details = p.opened.get(r.poster_id);
    let inside;
    if (!r.sealed) {
      inside = `<p class="muted">This was shown until ${app.timeHTML(r.until)} and has been taken down.</p>`;
    } else if (!details) {
      inside = `<p>This was sealed to a key this browser no longer has, so it can't be opened here.</p>`;
    } else {
      const lines = [];
      if (details.name) {
        lines.push(`<dt>Name</dt><dd><strong><bdi>${app.esc(details.name)}</bdi></strong> <span class="muted">what they call themselves; not checked</span></dd>`);
      }
      if (details.address) {
        lines.push(`<dt>Address</dt><dd><strong><bdi>${app.esc(details.address)}</bdi></strong> <span class="muted">the address their badge was issued to</span></dd>`);
      }
      inside = `<dl>${lines.join("")}</dl>
        <p class="muted">Shown here until ${app.timeHTML(r.until)}, in this browser only. Showing it to anyone else
          breaks the <a href="/rules">rules</a>.</p>`;
    }
    const open = p.unfolded.has(r.poster_id) ? " open" : "";
    return `<details class="reveal-card" data-from="${app.esc(r.poster_id)}"${open}>
      <summary>${who(r)} and you showed each other ${SHOWS[r.shows].swap}</summary>${inside}</details>`;
  });
  // An entry goes when another badge makes its own, and these with it.
  const last = p.current || !revealed.some((r) => r.sealed)
    ? ""
    : `<p class="muted">You made ${revealed.length === 1 ? "this" : "these"} with a badge this browser doesn't hold now.
        Taking part in this thread with another badge replaces ${revealed.length === 1 ? "it" : "them"}, so note down
        what you need first.</p>`;
  return items.join("") + last;
}

function outgoingHTML(outgoing) {
  const items = outgoing.map((r) => {
    const swap = SHOWS[r.shows].swap;
    if (r.status === "waiting") {
      return `<li>You asked ${who(r)} to swap ${swap}. No answer yet; the request ends ${app.timeHTML(r.until)}.
        <button class="link" type="button" data-reveal="withdraw" data-to="${app.esc(r.poster_id)}">Withdraw</button></li>`;
    }
    const ended = r.status === "withdrawn" ? "You withdrew it." : "There was no answer.";
    return `<li class="muted">You asked ${who(r)} to swap ${swap}. ${ended}</li>`;
  });
  return `<ul class="reveal-list">${items.join("")}</ul>`;
}

// othersHTML lists who is open here, with a way to ask each when the reader has
// the badge to do it with.
function othersHTML(p, badge) {
  const known = new Set([ownID(p)]);
  if (p.state && p.current) {
    for (const r of [...p.state.incoming, ...p.state.outgoing, ...p.state.revealed]) known.add(r.poster_id);
  }
  const others = p.open.filter((o) => !known.has(o.poster_id));
  if (!others.length) return "";
  const badges = new Map(p.posts.filter((post) => post.badge).map((post) => [post.poster_id, post.badge]));
  const items = others.map((o) => {
    const person = who({ poster_id: o.poster_id, badge: badges.get(o.poster_id) });
    const shows = SHOWS[o.shows];
    if (!badge) return `<li>${person} is open to swapping ${shows.swap}.</li>`;
    if (p.asking !== o.poster_id) {
      return `<li>${person} is open to swapping ${shows.swap}.
        <button class="link" type="button" data-reveal="ask" data-to="${app.esc(o.poster_id)}">Ask them</button></li>`;
    }
    const id = `reveal-ask-${app.esc(o.poster_id)}`;
    return `<li class="reveal-card"><h3 id="${id}-title" tabindex="-1">Ask ${person} to swap ${shows.swap}</h3>
      <p>They see your ID, your badge and that you asked. Only if they agree do they see ${shows.yours}, and you
        ${shows.each}. You can ask each person once.</p>
      ${stepFormHTML({
        step: "ask",
        id,
        to: o.poster_id,
        shows: o.shows,
        badge,
        fields: detailFieldsHTML(id, o.shows),
        submit: "Ask",
        cancel: true,
      })}</li>`;
  });
  return `<ul class="reveal-list">${items.join("")}</ul>`;
}

// doorHTML is the reader's own door: opening it, and what it says once open.
function doorHTML(p, badge) {
  const shows = p.current && p.state ? p.state.shows : "";
  const option = (value) =>
    `<option value="${value}"${value === (shows || "name") ? " selected" : ""}>${SHOWS[value].yours.replace("your", "My")}</option>`;
  const form = stepFormHTML({
    step: "open",
    id: "reveal-open",
    badge,
    fields: `
      <div class="field">
        <label class="label" for="reveal-open-shows">What we would each show</label>
        <select id="reveal-open-shows" data-field="shows">${["name", "address", "both"].map(option).join("")}</select>
      </div>`,
    submit: shows ? "Change it" : "Let people ask me",
  });
  if (shows) {
    return `<div class="reveal-door"><p>You are open to swapping ${SHOWS[shows].swap} here, as ${who({ poster_id: ownID(p) })}.
        <button class="link" type="button" data-reveal="close">Stop taking requests</button></p>
      <details><summary>Change what you would show</summary>${form}</details></div>`;
  }
  return `<details class="reveal-door"><summary>Let people here ask you</summary>
    <p>Nobody can ask you until you say they may. Your posts in this thread get a mark, and anyone with a badge who
      has posted here can ask, once. You decide each time.</p>${form}</details>`;
}
