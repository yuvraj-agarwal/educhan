// The volunteer moderators' page (mod.html): sign in with a one-time link, read
// the posts the content rules kept back and those that readers reported, and
// decide about each one. moderators.go and reports.go are the server's half.
//
// What strangers wrote goes onto the page through textContent alone, and nothing
// here writes markup (TestTheModeratorsPageWritesNoMarkup). Nothing is kept in
// the browser either: the sign-in is a cookie no script can read, and the first
// answer that says it has ended takes every post off the screen.

// REFRESH_MS is how often the page asks what is waiting while it is on screen.
const REFRESH_MS = 60 * 1000;
// ANSWER_MS is how long a request may go unanswered before the page gives it up.
const ANSWER_MS = 20 * 1000;
// SETTLE_MS is how long the button that publishes or removes takes no press once
// it is drawn: it stands where the button before it stood, and a double press
// there would otherwise decide the post.
const SETTLE_MS = 500;

// KINDS is everything a post can wait here for, in the order the page lists it:
// what can least wait comes first. held is what the content rules kept a post
// back for, and reported what a reader reported one for, in the words the reader
// chose; both are named as the server names them. help is what the site's own
// rules say to do about it (renderRules in app.js).
//
// A held post that could be a real threat, or from somebody after a child, or
// sexual about one, is left where it is: no reader can see it there, and whoever
// sent the moderator their link finds it there for the police. One that readers
// can see comes down first.
const KINDS = [
  {
    reported: "child_abuse",
    urgent: true,
    name: "Child abuse, or anything sexual about someone under 18",
    help: "Stop reading as soon as you see what it is, and don't open any links in it. Take it down, and then tell whoever sent you your link straight away. Give them the link at the top of the post, and don't describe it. If somebody is asking for help with something that happened to them, ask whoever sent you your link before you take it down.",
  },
  {
    reported: "threat",
    urgent: true,
    name: "A threat to hurt someone",
    help: "Could it be real? Take it down, and then tell whoever sent you your link straight away. Take down a threat that is only a joke too: those break the rules. Leave it up only if it threatens nobody, such as a line from a game or a story.",
  },
  {
    held: "threat",
    urgent: true,
    name: "Threat",
    help: "Could it be real? Leave it here, where no reader can see it, and tell whoever sent you your link straight away. Reject a threat that is only a joke: those break the rules too. Approve it only if it threatens nobody, such as a line from a game or a story.",
  },
  {
    reported: "self_harm",
    urgent: true,
    name: "Someone may hurt or kill themselves",
    help: "Leave it up if somebody is saying how they feel or asking for help, which is allowed here. If they say that it will be soon, call the police and tell whoever sent you your link. You can open the thread and answer them with the helplines from the rules. Take it down if it tells somebody to hurt or kill themselves, praises that or an eating disorder, or shows how.",
  },
  {
    reported: "about_me",
    urgent: true,
    name: "It's about me, or pretends to be me",
    help: "Take it down if the person could be recognised, if it is cruel, or if you can't tell. If it is about their private life, or has a private or fake picture of them, tell whoever sent you your link straight away as well. It can stay if it is plainly about nobody in particular, or only about what somebody in public life does in that job, such as a politician or the head of a university.",
  },
  {
    held: "grooming",
    name: "Grooming",
    help: "Could someone really be after a child, or is there sexual talk with or about someone under 18? Leave it here, where no reader can see it, and tell whoever sent you your link straight away. Otherwise, reject it if it asks to talk privately or meet, or looks for someone young to talk to or date. Approve it if the words only happen to look like that, such as a question about the age limit for an exam.",
  },
  {
    reported: "sexual",
    name: "Sexual in any other way",
    help: "Take it down if it is sexual at all, even as a joke. If it is about a real person's private life, or has a private or fake picture of them, tell whoever sent you your link straight away as well. Leave it up if it is biology, medicine or law, in plain words.",
  },
  {
    reported: "contact",
    name: "Asks for contact details, or to talk somewhere else",
    help: "Take it down if it asks how to reach somebody, gives a way to, such as a number written in words, or asks anyone to talk or meet somewhere else. If it could be someone who is after a child, tell whoever sent you your link straight away as well. Leave it up if it is only about an app.",
  },
  {
    held: "self_harm",
    name: "Self-harm",
    help: "Reject it if it tells somebody to hurt or kill themselves, praises that or an eating disorder, or shows how. Approve it if somebody is saying how they feel or asking for help, which is allowed here. If they say that it will be soon, call the police and tell whoever sent you your link.",
  },
  {
    reported: "personal_info",
    name: "Shares someone's personal information",
    help: "Take it down if it names somebody from the writer's own life, or gives a phone number, an address, a class or a username they could be found by. Then tell whoever sent you your link, who can delete it for good. Leave it up if it names a public person, such as a politician or the head of a university, about their public work, or who wrote a book.",
  },
  {
    reported: "harassment",
    name: "Bullying or hate",
    help: "Take it down if it goes after a person, not what they said: it humiliates or degrades them, for example about their looks, body, family, health or money, tells them that they are worthless, joins a pile-on, or follows them from thread to thread. One post can be enough. If the person says they are under 18 or having a hard time, and you aren't sure, take it down.\nTake it down too if it attacks people for who they are, such as their race, religion, caste, nationality, sex, gender, sexuality or disability.\nLeave it up if it only disagrees strongly, if it is rude about what somebody said, even with a word like \"idiot\", if it says that a religion, a country or a government is wrong, or if it discusses hate as a subject. One that only insults a god, a prophet or a holy book stays up too, but tell whoever sent you your link about it the same day, because in India it can be a crime.",
  },
  {
    reported: "spam",
    name: "Spam or adverts",
    help: "Take it down if it sells something, says the same thing again and again, or floods a thread or a board. Leave it up if it is only short, basic or badly written, or if somebody names a book or a course that helped them.",
  },
  {
    reported: "other",
    name: "Something else that breaks the rules",
    help: "Check it against the rules, which are linked at the bottom of this page, and the board's own, which some boards have at the top. Look out for drugs, weapons or stolen things for sale, easy money and fake jobs, fake papers, leaked exams, essays for sale, dangerous dares, and gore that is only meant to shock. If it praises a terrorist attack, take it down and tell whoever sent you your link straight away. Leave it up if it is only rude or in bad taste, about educhan and its moderators included, or if you only disagree with it.",
  },
  {
    held: "link",
    name: "A web address we don't know",
    help: "Don't open the address: nobody has checked what's there. If the post could be offering anything sexual about someone under 18, leave it here, where no reader can see it, and tell whoever sent you your link straight away. Approve it if nothing in it is an address after all, or if you know the site and it has nothing a 13-year-old shouldn't see. Reject it if you don't know the site, if anyone can put files or pictures on it, such as a cloud drive, or if it's a short link, which hides where it goes.",
  },
];

// OUT_OF_DATE stands in for a kind that is not in the list, which a newer server
// can send to a page that has been open since before it.
const OUT_OF_DATE = { name: "New kind", help: "This page is out of date. Reload it to see what to do about this one." };

// DECISIONS is what can be done about a post, by what it waits for (stateOf): to
// put it up or leave it up, or away with it. back takes the place of up for one
// that a report has hidden (decisionsFor). kind is a thread or a reply, whole the
// same with the replies that share its fate, and called the post's name. late is
// for a post that somebody else decided first.
const DECISIONS = {
  held: {
    up: {
      label: "Approve",
      ask: (kind) => `Publish this ${kind} for everyone to read?`,
      confirm: "Publish it",
      path: (place) => `/api/mod/held/${place}/approve`,
      done: (called) => `Published ${called}.`,
    },
    away: {
      label: "Reject",
      ask: (kind) => `Keep this ${kind} off the site? You can undo that for 14 days.`,
      confirm: "Reject it",
      path: (place) => `/api/mod/held/${place}/reject`,
      done: (called) => `Rejected ${called}. To undo that within 14 days, look under Removed.`,
    },
    late: (called) => `${called} had already been decided.`,
  },
  reported: {
    up: {
      label: "Leave it up",
      ask: (kind) => `Leave this ${kind} up, and take it off this list?`,
      confirm: "Leave it up",
      path: (place) => `/api/mod/reports/${place}/keep`,
      done: (called) => `Left up ${called}.`,
    },
    back: {
      label: "Put it back",
      ask: (kind, whole) => `Put back this ${whole} for everyone to read?`,
      confirm: "Put it back",
      path: (place) => `/api/mod/reports/${place}/keep`,
      done: (called) => `Put back ${called}.`,
    },
    away: {
      label: "Take it down",
      ask: (kind, whole) => `Take down this ${whole}? You can undo that for 14 days.`,
      confirm: "Take it down",
      path: (place) => `/api/mod/reports/${place}/take-down`,
      done: (called) => `Took down ${called}. To undo that within 14 days, look under Removed.`,
    },
    late: (called) => `${called} had already been decided.`,
  },
  removed: {
    up: {
      label: "Put it back",
      ask: (kind, whole) => `Put back this ${whole} for everyone to read?`,
      confirm: "Put it back",
      path: (place) => `/api/mod/held/${place}/put-back`,
      done: (called) => `Put back ${called}.`,
    },
    late: (called) => `${called} is back already, or it is too late to put it back.`,
  },
};

const $ = (id) => document.getElementById(id);
const TITLE = document.title;

// link is the secret of a one-time link the page was opened with, until it is
// used or is known to be no use.
let link = "";
// lookingBack is set while the page lists the posts that were removed, in place
// of those that wait for a decision.
let lookingBack = false;
// asked counts the times the page has asked what to list, so that only the answer
// to the last is used: an earlier one may still list a post decided since.
let asked = 0;
// answer is the newest answer: the posts to list and how many there are of them
// (total), how many wait in all and how many were removed.
let answer = null;
// newest is what the newest answer to list it says about the post on each card.
const newest = new WeakMap();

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

// refresh asks what there is to list and shows it, or why it can't: signedOut is
// what to say if this browser turns out not to be signed in.
//
// The posts on screen stay where they are while any of them is still to be
// decided, so that nothing moves away from somebody reading it, or under their
// thumb. One that has been decided elsewhere is marked, and more are offered in
// the header.
async function refresh(signedOut = "") {
  const mine = ++asked;
  const answers = await Promise.all([
    call("GET", "/api/mod/held" + (lookingBack ? "?reason=removed" : "")),
    call("GET", "/api/mod/reports"),
  ]);
  if (mine !== asked) return;
  if (answers.some(({ status }) => status === 401)) {
    if (!link) {
      showSignedOut(signedOut);
      return;
    }
    show("view-sign-in");
    complain("");
    $("sign-in-title").focus();
    return;
  }
  if (answers.some(({ status }) => status !== 200)) {
    complain("Couldn't reach educhan. This page tries again every minute.");
    return;
  }
  const [held, reported] = answers.map(({ data }) => data);
  answer = {
    posts: lookingBack ? held.posts : [...reported.posts, ...held.posts].sort((a, b) => rank(a) - rank(b)),
    total: lookingBack ? held.total : reported.total + held.total,
    waiting: Object.values(held.by_reason).reduce((sum, n) => sum + n, reported.total),
    removed: held.removed,
  };
  complain("");
  forgetLink();
  const arriving = $("view-queue").hidden;
  show("view-queue");
  $("moderator").textContent = held.moderator;
  drawCounts();
  bringUpToDate();
  if ($("cards").querySelector(".card:not(.decided)")) {
    offerMore();
  } else {
    drawPosts();
  }
  if (arriving) $("queue-title").focus();
}

function drawCounts() {
  const { waiting, removed } = answer;
  $("queue-title").textContent = `${waiting || "No"} ${waiting === 1 ? "post" : "posts"} waiting`;
  document.title = waiting ? `(${waiting}) ${TITLE}` : TITLE;
  $("show-waiting").textContent = `Waiting ${waiting}`;
  $("show-waiting").setAttribute("aria-pressed", String(!lookingBack));
  $("show-removed").textContent = `Removed ${removed}`;
  $("show-removed").setAttribute("aria-pressed", String(lookingBack));
}

// bringUpToDate writes what the newest answer says onto the posts on screen, and
// greys out those that are off the list, because another moderator has decided
// them. An answer that has room for only some of a long list cannot say that
// about the others.
function bringUpToDate() {
  const listed = new Map(answer.posts.map((post) => [keyOf(post), post]));
  for (const card of $("cards").querySelectorAll(".card:not(.decided)")) {
    const post = listed.get(card.dataset.key);
    if (post) {
      fillIn(card, post);
    } else if (answer.posts.length === answer.total && card.querySelector(".ask").hidden) {
      card.classList.add("decided");
      card.querySelector(".state").textContent = "Already decided";
      for (const button of card.querySelectorAll("button")) button.disabled = true;
    }
  }
}

function offerMore() {
  const shown = new Set(Array.from($("cards").querySelectorAll(".card"), (card) => card.dataset.key));
  const more = answer.posts.filter((post) => !shown.has(keyOf(post)));
  const urgent = lookingBack ? 0 : more.filter(isUrgent).length;
  $("show-more").hidden = more.length === 0;
  $("show-more").textContent = `Show ${more.length} more${urgent ? ` (${urgent} urgent)` : ""}`;
}

// drawPosts lists what the newest answer does, under the lines that say what
// became of the posts decided here before.
function drawPosts() {
  const { posts, total } = answer;
  for (const card of $("cards").querySelectorAll(".card")) card.remove();
  $("cards").append(...posts.map(cardFor));
  $("show-more").hidden = true;
  $("kept").hidden = !lookingBack || posts.length === 0;
  $("nothing").hidden = posts.length > 0;
  $("nothing").textContent = lookingBack
    ? "Nothing has been removed in the last 14 days."
    : "Nothing is waiting. While this page is open, it checks every minute.";
  $("rest").hidden = total === posts.length;
  $("rest").textContent = lookingBack
    ? `Showing the last ${posts.length} of ${total}.`
    : `Showing ${posts.length} of ${total}. The rest follow as these are decided.`;
}

// list changes between the posts that wait and the ones that were removed.
function list(removed) {
  lookingBack = removed;
  drawCounts();
  $("cards").replaceChildren();
  $("kept").hidden = $("nothing").hidden = $("rest").hidden = $("show-more").hidden = true;
  refresh();
}

/* One post ---------------------------------------------------------------- */

// stateOf is what a post waits for: "held" until it is decided whether it goes up,
// "reported" until it is decided whether it stays, or "removed" once somebody
// has rejected it or taken it down.
function stateOf(post) {
  if (post.undo_until) return "removed";
  return post.held_reason ? "held" : "reported";
}

function decisionsFor(post) {
  const decisions = DECISIONS[stateOf(post)];
  return post.hidden ? { ...decisions, up: decisions.back } : decisions;
}

// placeOf names a post the way the routes that decide it do.
function placeOf(post) {
  return `${encodeURIComponent(post.board)}/${post.thread_no}/${post.no}`;
}

// keyOf tells apart what is listed. The state is part of it because a post that
// was approved can be reported afterwards, and is then to be decided again.
function keyOf(post) {
  return `${stateOf(post)}/${placeOf(post)}`;
}

// kindsOf is why a post is listed, the most serious reason first. There is none
// for one that was removed with the key when nobody had reported it.
function kindsOf(post) {
  const find = (what, name) => KINDS.find((kind) => kind[what] === name) ?? OUT_OF_DATE;
  if (post.reports.length) return post.reports.map(({ category }) => find("reported", category));
  return post.held_reason === "taken_down" ? [] : [find("held", post.held_reason)];
}

// rank is a post's place in the list, by the most serious reason it is there for.
// A kind this page does not know goes first: nothing says that it can wait.
function rank(post) {
  return KINDS.indexOf(kindsOf(post)[0]);
}

function isUrgent(post) {
  return kindsOf(post).some((kind) => kind.urgent);
}

// boardPath is the one app.js draws the site's own links with: a university's
// community, stored as u-iitb, is at /u/iitb/.
function boardPath(slug) {
  return slug.startsWith("u-") ? `/u/${encodeURIComponent(slug.slice(2))}/` : `/${encodeURIComponent(slug)}/`;
}

function counted(count, one, many) {
  return `${count || "no"} ${count === 1 ? one : many}`;
}

// since is how long ago something was, going by this device's clock.
function since(when) {
  const minutes = Math.max(0, Math.floor((Date.now() - new Date(when)) / 60000));
  if (minutes < 1) return "under a minute";
  if (minutes < 60) return `${minutes} min`;
  if (minutes < 48 * 60) return `${Math.floor(minutes / 60)} h`;
  return `${Math.floor(minutes / (24 * 60))} days`;
}

// visibility says whether readers can see a post, and for one that was removed how
// long is left to put it back.
function visibility(post) {
  if (stateOf(post) === "held") return "Not on the site yet";
  if (stateOf(post) === "removed") {
    const days = Math.ceil((new Date(post.undo_until) - Date.now()) / (24 * 60 * 60 * 1000));
    if (staysOff(post) || days < 1) return "Hidden";
    return `Hidden. You can put it back for ${counted(days, "more day", "more days")}`;
  }
  if (post.thread_expired) return "No longer on the site";
  if (post.hidden) return "Hidden until it is decided";
  return post.thread_hidden ? "Hidden with its thread" : "On the site now";
}

// unseen is whether a post has a picture that the moderator cannot look at: this
// page shows none yet, and a thread only those of posts that are on the site.
function unseen(post) {
  return Boolean(post.attachment) && (stateOf(post) !== "reported" || Boolean(post.hidden));
}

// staysOff is whether a moderator cannot put a post up.
function staysOff(post) {
  return unseen(post) || (stateOf(post) === "removed" && post.thread_expired);
}

// notesOn is what else to know before deciding about a post.
function notesOn(post) {
  const state = stateOf(post);
  const notes = [];
  if (state === "removed" && !kindsOf(post).length) {
    notes.push("Nobody reported this one. Whoever sent you your link removed it, so ask them before you put it back.");
  }
  if (post.thread_expired) {
    notes.push(state === "removed"
      ? "Its thread's time on the site is over, so it can't be put back."
      : "Its thread's time on the site is over, so no reader can see it, whatever you decide.");
  } else if (post.thread_hidden && !post.is_op) {
    notes.push("Its whole thread is hidden too, so no reader can see it until that is back.");
  }
  if (post.attachment) {
    notes.push("This post has a picture, which this page can't show yet.");
    if (unseen(post)) {
      notes.push(`Only whoever sent you your link can ${state === "held" ? "approve it" : "put it back"}.`);
    } else if (!post.thread_hidden && !post.thread_expired) {
      notes.push("Open the thread to see it.");
    }
  }
  if (post.reports.some(({ count }) => count > 1)) notes.push("One person can report a post more than once.");
  return notes.join(" ");
}

// fillIn writes a post onto its card, and again with every answer that still
// lists it: while it waits, it can be reported for something worse, or go out of
// sight with its thread.
function fillIn(card, post) {
  newest.set(card, post);
  const part = (name) => card.querySelector(`.${name}`);
  const button = (what) => card.querySelector(`[data-do="${what}"]`);
  // fill writes a part of the card, and puts it away when there is nothing in it.
  // It leaves the words that have not changed alone, for whoever has selected some.
  const fill = (name, text) => {
    if (part(name).textContent !== text) part(name).textContent = text;
    part(name).hidden = !text;
  };
  const state = stateOf(post);
  const kinds = kindsOf(post);

  card.classList.toggle("urgent", state !== "removed" && isUrgent(post));
  card.classList.toggle("up", state === "reported" && !post.hidden && !post.thread_hidden && !post.thread_expired);
  fill("state", visibility(post));
  const reasons = kinds.map(({ name }, i) => (
    post.reports.length ? `${name} (${counted(post.reports[i].count, "report", "reports")})` : name
  ));
  fill("reason", reasons.length ? `${reasons.join("; ")}:` : "");

  let thread = `thread ${post.thread_no}`;
  if (post.is_op) thread = state === "held" ? "a new thread" : `a thread with ${counted(post.replies, "reply", "replies")}`;
  fill("where", `${calledOf(post)}, ${post.is_op ? "" : "a reply in "}`);
  fill("in-thread", thread);
  // The post's own address, also while readers can't open it: it is what to copy
  // for whoever sent the link, who can act on the post with it.
  part("context").href = `${boardPath(post.board)}thread/${post.thread_no}#p${post.no}`;

  fill("name", post.name);
  fill("trip", post.tripcode);
  fill("badge", post.badge && `Verified: ${post.badge}`);
  fill("pid", `ID: ${post.poster_id}`);
  const time = card.querySelector("time");
  time.dateTime = post.created_at;
  time.title = new Date(post.created_at).toLocaleString();
  time.textContent = state === "held" ? `waiting ${since(post.created_at)}` : `posted ${since(post.created_at)} ago`;

  fill("subject", post.subject);
  fill("words", post.body);
  // Who to call about somebody at a university, on a post in its community. A
  // moderator is likely to live somewhere else, so their own police is not it.
  const { campus } = post;
  part("campus").hidden = !campus;
  if (campus) {
    fill("campus-words", `This is in the community about ${campus.university}, ${campus.country}. If anyone there could be in danger, call ${campus.security.name} first:`);
    fill("campus-phone", campus.security.phone);
    part("campus-phone").href = `tel:${campus.security.phone.replaceAll(" ", "")}`;
  }
  fill("note", notesOn(post));
  // What to do about each reason, and nothing about a post that is removed already.
  fill("help", state === "removed" ? "" : kinds.map(({ help }) => help).join("\n\n"));
  for (const choice of part("choose").children) choice.textContent = decisionsFor(post)[choice.dataset.do].label;
  button("up").disabled = staysOff(post);
}

// calledOf is what the page calls a post.
function calledOf(post) {
  return `No. ${post.no} on ${boardPath(post.board)}`;
}

function cardFor(post) {
  const card = $("card").content.firstElementChild.cloneNode(true);
  const part = (name) => card.querySelector(`.${name}`);
  const button = (what) => card.querySelector(`[data-do="${what}"]`);
  const place = placeOf(post);

  card.dataset.key = keyOf(post);
  const heading = card.querySelector("h2");
  heading.id = `post-${place.replaceAll("/", "-")}`;
  if (!decisionsFor(post).away) button("away").remove();
  fillIn(card, post);

  // Each decision is asked about once more, under the words it is about.
  let chosen = null;
  let decision = null;
  let askedAt = 0;
  for (const choice of part("choose").children) {
    // Which post a button is for, said with its name.
    choice.setAttribute("aria-describedby", heading.id);
    choice.addEventListener("click", () => {
      const now = newest.get(card);
      const kind = now.is_op ? "thread" : "reply";
      const whole = now.replies ? `thread and its ${counted(now.replies, "reply", "replies")}` : kind;
      chosen = choice;
      decision = decisionsFor(now)[choice.dataset.do];
      askedAt = performance.now();
      part("question").textContent = decision.ask(kind, whole);
      button("confirm").textContent = decision.confirm;
      button("confirm").classList.toggle("primary", choice === button("up"));
      button("confirm").classList.toggle("danger", choice === button("away"));
      part("choose").hidden = true;
      part("ask").hidden = false;
      part("question").focus({ preventScroll: true });
    });
  }
  const failed = (text) => {
    part("failed").textContent = text;
    part("failed").hidden = !text;
  };
  button("confirm").addEventListener("click", async () => {
    if (performance.now() - askedAt < SETTLE_MS) return;
    failed("");
    button("confirm").disabled = button("cancel").disabled = true;
    const { status } = await call("POST", decision.path(place));
    if (status === 401) {
      showSignedOut("");
    } else if (status === 200) {
      settle(card, decision.done(calledOf(post)));
    } else if (status === 409 || status === 404) {
      settle(card, decisionsFor(post).late(calledOf(post)));
    } else {
      button("confirm").disabled = button("cancel").disabled = false;
      failed("That may not have gone through. Check your connection and press again.");
      button("confirm").focus({ preventScroll: true });
    }
  });
  button("cancel").addEventListener("click", () => {
    failed("");
    part("ask").hidden = true;
    part("choose").hidden = false;
    chosen.focus({ preventScroll: true });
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
  refresh();
}

$("show-waiting").addEventListener("click", () => list(false));
$("show-removed").addEventListener("click", () => list(true));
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
