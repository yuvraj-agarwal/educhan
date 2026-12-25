// The volunteer moderators' page (mod.html): sign in with a one-time link, read
// the posts the content rules kept back, and approve or reject each one.
// moderators.go is the server's half.
//
// What strangers wrote goes onto the page through textContent alone, and nothing
// here writes markup (TestTheModeratorsPageWritesNoMarkup). Nothing is kept in
// the browser either: the sign-in is a cookie no script can read, and the first
// answer that says it has ended takes every post off the screen.

// REFRESH_MS is how often the page asks what is waiting while it is on screen.
const REFRESH_MS = 60 * 1000;
// ANSWER_MS is how long a request may go unanswered before the page gives it up.
const ANSWER_MS = 20 * 1000;
// SETTLE_MS is how long the button that publishes or deletes takes no press once
// it is drawn: it stands where the button before it stood, and a double press
// there would otherwise decide the post.
const SETTLE_MS = 500;

// REASONS are what a post can be held for, in the order the filters list them,
// with what the site's own rules say to do about each (renderRules in app.js).
// Rejecting deletes the only copy there is, and a report to the police needs it,
// so a threat or an approach to a child that could be real is left where it is,
// and so is sexual talk with or about one.
const REASONS = {
  threat: {
    one: "Threat",
    many: "Threats",
    none: "No threats are waiting.",
    help: "Could it be real? Leave it here and tell whoever sent you your link straight away, because rejecting deletes it for good. Reject a threat that is only a joke: those break the rules too. Approve it only if it threatens nobody, such as a line from a game or a story.",
  },
  grooming: {
    one: "Grooming",
    many: "Grooming",
    none: "No posts that look like grooming are waiting.",
    help: "Could someone really be after a child, or is there sexual talk with or about someone under 18? Leave it here and tell whoever sent you your link straight away, because rejecting deletes it for good. Otherwise, reject it if it asks to talk privately or meet, or looks for someone young to talk to or date. Approve it if the words only happen to look like that, such as a question about the age limit for an exam.",
  },
  self_harm: {
    one: "Self-harm",
    many: "Self-harm",
    none: "No posts about self-harm are waiting.",
    help: "Reject it if it tells someone to hurt or kill themselves, encourages that or an eating disorder, or shows how. Approve it if someone is saying how they feel or asking for help, which is allowed here.",
  },
};

const $ = (id) => document.getElementById(id);
const TITLE = document.title;

// link is the secret of a one-time link the page was opened with, until it is
// used or is known to be no use.
let link = "";
// reason is the filter pressed, and "" for every post.
let reason = "";
// asked counts the times the page has asked what is waiting, so that only the
// answer to the last is used: an earlier one may still list a post decided since.
let asked = 0;
// answer is the newest answer.
let answer = null;

// call sends one request with the header every request from this page carries
// (fromModPage in moderators.go), and resolves to the answer's status, which is
// 0 when none came, and what it says.
async function call(method, path, body) {
  const giveUp = new AbortController();
  const timer = setTimeout(() => giveUp.abort(), ANSWER_MS);
  const request = { method, headers: { "X-Educhan-Mod": "1" }, signal: giveUp.signal };
  if (body) {
    request.headers["Content-Type"] = "application/json";
    request.body = JSON.stringify(body);
  }
  try {
    const res = await fetch(path, request);
    return { status: res.status, data: await res.json() };
  } catch {
    return { status: 0, data: null };
  } finally {
    clearTimeout(timer);
  }
}

/* Views ------------------------------------------------------------------- */

function show(view) {
  for (const id of ["view-loading", "view-sign-in", "view-signed-out", "view-queue"]) {
    $(id).hidden = id !== view;
  }
  $("signed-in").hidden = $("waiting").hidden = view !== "view-queue";
  if (view === "view-queue") return;
  // No post stays in the page behind another view.
  answer = null;
  $("cards").replaceChildren();
  document.title = TITLE;
}

// complain says what went wrong at the top of the screen, and "" takes it back.
function complain(text) {
  $("notice").textContent = text;
  $("notice").hidden = !text;
}

function showSignedOut(why) {
  // An answer still on its way is to a browser that was signed in.
  asked++;
  show("view-signed-out");
  complain("");
  $("signed-out-why").textContent = why;
  $("signed-out-why").hidden = !why;
  $("signed-out-title").focus();
}

/* Signing in and out ------------------------------------------------------ */

// linkInAddress finds the secret of a one-time link in the part of the address
// after the "#", whatever a chat app has added around it.
function linkInAddress() {
  const found = location.hash.match(/[0-9a-f]{64}/);
  return found ? found[0] : "";
}

function forgetLink() {
  link = "";
  if (location.hash) history.replaceState(null, "", location.pathname);
}

// start draws the page for the address it is at. The server is asked first even
// when that is a one-time link: a moderator who opens theirs again later, as the
// quickest way back here, is signed in already and has no use for the button.
function start() {
  link = linkInAddress();
  complain("");
  show("view-loading");
  refresh();
}

async function signIn() {
  complain("");
  $("sign-in").disabled = true;
  const { status } = await call("POST", "/api/mod/session", { link });
  $("sign-in").disabled = false;
  if (status !== 200 && status !== 403) {
    complain("Couldn't sign in. Check your connection and press again.");
    return;
  }
  // Either way the server is asked. A link that is refused may have signed this
  // browser in before, in another tab or at a press whose answer never arrived,
  // and one that is taken is no use to a browser that drops the cookie.
  forgetLink();
  show("view-loading");
  refresh(status === 403
    ? "That link no longer works. It has been used, or it is more than a day old."
    : "This browser didn't keep you signed in. It may be blocking cookies. Ask for a new link, and open it in another browser.");
}

async function signOut() {
  $("sign-out").disabled = true;
  const { status } = await call("DELETE", "/api/mod/session");
  $("sign-out").disabled = false;
  if (status === 200) {
    showSignedOut("You signed out of this browser.");
  } else {
    complain("Couldn't sign out. Check your connection and press again.");
  }
}

/* The list ---------------------------------------------------------------- */

// refresh asks what is waiting and shows it, or why it can't: signedOut is what
// to say if this browser turns out not to be signed in.
//
// The posts on screen stay where they are while any of them is still to be
// decided, so that nothing moves away from somebody reading it, or under their
// thumb. One that has been decided elsewhere is marked, and more are offered in
// the header.
async function refresh(signedOut = "") {
  const mine = ++asked;
  const { status, data } = await call("GET", "/api/mod/held" + (reason && `?reason=${reason}`));
  if (mine !== asked) return;
  if (status === 401 && link) {
    show("view-sign-in");
    complain("");
    $("sign-in-title").focus();
    return;
  }
  if (status === 401) {
    showSignedOut(signedOut);
    return;
  }
  if (status !== 200) {
    complain("Couldn't reach educhan. This page tries again every minute.");
    return;
  }
  answer = data;
  complain("");
  forgetLink();
  const arriving = $("view-queue").hidden;
  show("view-queue");
  $("moderator").textContent = data.moderator;
  drawCounts();
  markDecided();
  if ($("cards").querySelector(".card:not(.decided)")) {
    offerMore();
  } else {
    drawPosts();
  }
  if (arriving) $("queue-title").focus();
}

function drawCounts() {
  const all = Object.values(answer.by_reason).reduce((sum, n) => sum + n, 0);
  $("queue-title").textContent = `${all || "No"} ${all === 1 ? "post" : "posts"} waiting`;
  document.title = all ? `(${all}) ${TITLE}` : TITLE;
  for (const button of $("filters").children) {
    const which = button.dataset.reason;
    button.textContent = which ? `${REASONS[which].many} ${answer.by_reason[which] ?? 0}` : `All ${all}`;
    button.setAttribute("aria-pressed", String(which === reason));
  }
}

// placeOf names a post the way the routes that decide it do.
function placeOf(post) {
  return `${encodeURIComponent(post.board)}/${post.thread_no}/${post.no}`;
}

// markDecided greys out the posts on screen that are no longer waiting, because
// another moderator has decided them. An answer that lists only the first of a
// long queue cannot say that about the others.
function markDecided() {
  if (answer.posts.length < answer.total) return;
  const waiting = new Set(answer.posts.map(placeOf));
  for (const card of $("cards").querySelectorAll(".card:not(.decided)")) {
    if (waiting.has(card.dataset.place) || !card.querySelector(".ask").hidden) continue;
    card.classList.add("decided");
    card.querySelector(".reason").textContent = "Already decided:";
    for (const button of card.querySelectorAll("button")) button.disabled = true;
  }
}

function offerMore() {
  const shown = new Set(Array.from($("cards").querySelectorAll(".card"), (card) => card.dataset.place));
  const more = answer.posts.filter((post) => !shown.has(placeOf(post)));
  const threats = more.filter((post) => post.held_reason === "threat").length;
  const among = threats ? ` (${threats} ${threats === 1 ? "threat" : "threats"})` : "";
  $("show-more").hidden = more.length === 0;
  $("show-more").textContent = `Show ${more.length} more${among}`;
}

// drawPosts lists what the newest answer does, under the lines that say what
// became of the posts decided here before.
function drawPosts() {
  for (const card of $("cards").querySelectorAll(".card")) card.remove();
  $("cards").append(...answer.posts.map(cardFor));
  $("show-more").hidden = true;
  $("nothing").hidden = answer.posts.length > 0;
  $("nothing").textContent = reason ? REASONS[reason].none : "Nothing is waiting. While this page is open, it checks every minute.";
  $("rest").hidden = answer.total === answer.posts.length;
  $("rest").textContent = `Showing the first ${answer.posts.length} of ${answer.total}. The rest follow as these are decided.`;
}

/* One post ---------------------------------------------------------------- */

// boardPath is the one app.js draws the site's own links with: an institution's
// board, stored as u-iitb, is at /u/iitb/.
function boardPath(slug) {
  return slug.startsWith("u-") ? `/u/${encodeURIComponent(slug.slice(2))}/` : `/${encodeURIComponent(slug)}/`;
}

// waited is how long ago a post was sent, going by this device's clock.
function waited(sent) {
  const minutes = Math.max(0, Math.floor((Date.now() - new Date(sent)) / 60000));
  if (minutes < 1) return "waiting under a minute";
  if (minutes < 60) return `waiting ${minutes} min`;
  if (minutes < 48 * 60) return `waiting ${Math.floor(minutes / 60)} h`;
  return `waiting ${Math.floor(minutes / (24 * 60))} days`;
}

function cardFor(post) {
  const card = $("card").content.firstElementChild.cloneNode(true);
  const part = (name) => card.querySelector(`.${name}`);
  const button = (what) => card.querySelector(`[data-do="${what}"]`);
  // fill writes a part of the card, and puts it away when there is nothing in it.
  const fill = (name, text) => {
    part(name).textContent = text;
    part(name).hidden = !text;
  };
  const about = REASONS[post.held_reason] ?? { one: "Held", help: "" };
  const kind = post.is_op ? "thread" : "reply";
  const called = `No. ${post.no} on ${boardPath(post.board)}`;

  card.dataset.place = placeOf(post);
  card.classList.toggle("threat", post.held_reason === "threat");
  fill("reason", `${about.one}:`);
  fill("where", `${called}, ${post.is_op ? "a new thread" : "a reply in"}`);
  part("context").hidden = post.is_op;
  part("context").href = `${boardPath(post.board)}thread/${post.thread_no}`;
  fill("thread-no", String(post.thread_no));
  fill("name", post.name);
  fill("trip", post.tripcode);
  fill("badge", post.badge && `Verified: ${post.badge}`);
  fill("pid", `ID: ${post.poster_id}`);
  fill("subject", post.subject);
  fill("words", post.body);
  fill("help", about.help);
  const time = card.querySelector("time");
  time.dateTime = post.created_at;
  time.title = new Date(post.created_at).toLocaleString();
  time.textContent = waited(post.created_at);
  part("picture").hidden = !post.attachment;
  button("approve").disabled = Boolean(post.attachment);

  // Which post a button is for, said with its name.
  const heading = card.querySelector("h2");
  heading.id = `post-${card.dataset.place.replaceAll("/", "-")}`;
  button("approve").setAttribute("aria-describedby", heading.id);
  button("reject").setAttribute("aria-describedby", heading.id);

  // Each decision is asked about once more, under the words it is about.
  let action = "";
  let askedAt = 0;
  const ask = (what) => {
    action = what;
    askedAt = performance.now();
    const approving = what === "approve";
    part("question").textContent = approving ? `Publish this ${kind} for everyone to read?` : `Delete this ${kind} for good?`;
    button("confirm").textContent = approving ? "Publish it" : "Delete it";
    button("confirm").classList.toggle("primary", approving);
    button("confirm").classList.toggle("danger", !approving);
    part("choose").hidden = true;
    part("ask").hidden = false;
    part("question").focus({ preventScroll: true });
  };
  const decide = async () => {
    if (performance.now() - askedAt < SETTLE_MS) return;
    fill("failed", "");
    button("confirm").disabled = button("cancel").disabled = true;
    const { status } = await call("POST", `/api/mod/held/${card.dataset.place}/${action}`);
    if (status === 401) {
      showSignedOut("");
    } else if (status === 200) {
      settle(card, `${action === "approve" ? "Published" : "Deleted"} ${called}.`);
    } else if (status === 409 || status === 404) {
      settle(card, `${called} had already been decided.`);
    } else {
      button("confirm").disabled = button("cancel").disabled = false;
      fill("failed", "That may not have gone through. Check your connection and press again.");
      button("confirm").focus({ preventScroll: true });
    }
  };
  button("approve").addEventListener("click", () => ask("approve"));
  button("reject").addEventListener("click", () => ask("reject"));
  button("confirm").addEventListener("click", decide);
  button("cancel").addEventListener("click", () => {
    fill("failed", "");
    part("ask").hidden = true;
    part("choose").hidden = false;
    button(action).focus({ preventScroll: true });
  });
  return card;
}

// settle leaves one line where a post stood that is decided, for the moderator to
// read now and to look back at.
function settle(card, text) {
  const line = document.createElement("p");
  line.className = "settled";
  line.tabIndex = -1;
  line.textContent = text;
  if (card.isConnected) {
    card.replaceWith(line);
    line.focus({ preventScroll: true });
  }
  refresh();
}

/* Keeping up -------------------------------------------------------------- */

// keepUp asks again, unless the page is out of sight or showing nothing that an
// answer would change.
function keepUp() {
  if (document.hidden || ($("view-queue").hidden && $("view-loading").hidden)) return;
  for (const time of $("cards").querySelectorAll("time")) time.textContent = waited(time.dateTime);
  refresh();
}

for (const which of ["", ...Object.keys(REASONS)]) {
  const button = document.createElement("button");
  button.type = "button";
  button.className = "btn subtle";
  button.dataset.reason = which;
  button.addEventListener("click", () => {
    reason = which;
    drawCounts();
    $("cards").replaceChildren();
    $("nothing").hidden = $("rest").hidden = $("show-more").hidden = true;
    refresh();
  });
  $("filters").append(button);
}
$("show-more").addEventListener("click", () => {
  $("cards").replaceChildren();
  drawPosts();
  window.scrollTo(0, 0);
  $("queue-title").focus({ preventScroll: true });
});
$("sign-in").addEventListener("click", signIn);
$("sign-out").addEventListener("click", signOut);

setInterval(keepUp, REFRESH_MS);
document.addEventListener("visibilitychange", keepUp);
// The Back button can bring the page back whole, with what it showed then.
window.addEventListener("pageshow", (event) => {
  if (event.persisted) start();
});
// Another link pasted into the address of a page that is open does not load it
// again.
window.addEventListener("hashchange", () => {
  if (linkInAddress()) start();
});
start();
