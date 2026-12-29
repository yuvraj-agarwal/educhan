// The posting page, /post: one form for every topic, for a reader who knows what
// they want to say before they know which board it belongs on. app.js draws the
// page and sends the post, as it does from a board; what is here is the choice
// of topic. The topics are a row of buttons under the message, and typing / or #
// in the message narrows them to the ones that match, so nobody has to leave the
// sentence they are in to say where it goes. While there are university
// communities (communities.js) they are in the row too, after the topics, and
// typing @ narrows it to those. "Topic" below is either.
//
// Nothing here is sent or kept. A topic is chosen by the reader and never
// guessed from what they write, so a post cannot go to a board they did not
// name. Typing @ and a name tells nobody that they were named.

import { communityFormNote, communityRules, placeName, typedName } from "./communities.js";

// What this module needs of app.js, given once at start-up (connectCompose).
let app = null;
// The topic being typed, while the buttons are narrowed to it: the message it is
// in, where it starts and ends there, the topics it matches, the one Enter
// picks, if any, and whether the reader chose that one with the arrow keys.
let typing = null;
// Where a topic starts that the reader pressed Escape on. It is then text like
// any other, until the cursor leaves it.
let dismissed = null;

const MESSAGE = "form[data-compose] textarea";
const TOPIC = 'form[data-compose] input[name="board"]';
const HINT = "Pick one, or type / or # in your message to find it.";
const HINT_WITH_COMMUNITIES = "Pick one, or type / or # for a topic, or @ for a university, in your message to find it.";
const NO_COMMUNITY = "There's no community for that university yet. Pick a topic, or type @ to see the ones there are.";
// A topic as it is typed: /, # or @ at the start of a word, so that neither
// "and/or" nor a web address nor an email address nor >>>/math/ is one.
const TYPED = "[/#@][\\p{L}\\p{N}][\\p{L}\\p{N}-]*";
const BEING_TYPED = /(?:^|\s)([/#@][\p{L}\p{N}-]*)$/u;
const JUST_TYPED = new RegExp(`(?:^|\\s)(${TYPED})/?[.,:;!?)]*\\s$`, "u");
const EVERY_TYPED = new RegExp(`(^|\\s)(${TYPED})/?[.,:;!?)]*(?=\\s|$)`, "gu");
// From this many letters on, Enter picks a topic by its name ("#comp") as well
// as by its slug. Shorter ones may be anything: "/s" ends a sarcastic sentence.
const NAME_LETTERS = 3;

export function connectCompose(helpers) {
  app = helpers;
  app.main.addEventListener("input", (event) => {
    if (!event.target.matches(MESSAGE)) return;
    if (!event.isComposing && /^insert/.test(event.inputType || "insert")) {
      topicJustTyped(event.target);
    }
    follow(event.target);
  });
  // The text is left alone while a keyboard is still composing a word, as most
  // phone keyboards do for every word, and read again once it is done.
  app.main.addEventListener("compositionend", (event) => {
    if (!event.target.matches(MESSAGE)) return;
    topicJustTyped(event.target);
    follow(event.target);
  });
  document.addEventListener("selectionchange", () => {
    if (document.activeElement && document.activeElement.matches(MESSAGE)) follow(document.activeElement);
  });
  app.main.addEventListener("keydown", (event) => {
    if (event.target.matches(TOPIC) && event.key === "Enter") {
      // Enter on a topic picks it. It would send the form otherwise, which is
      // not what a press on a topic asks for.
      event.preventDefault();
      event.target.click();
    } else if (event.target.matches(MESSAGE)) {
      pressedWhileTyping(event);
    }
  });
  // Enter is taken as the new line it would put in, rather than as a key: that
  // is what a phone's keyboard sends for it, and what the Enter that ends a word
  // still being composed never sends.
  app.main.addEventListener("beforeinput", (event) => {
    if (!event.target.matches(MESSAGE) || !/^insert(LineBreak|Paragraph)$/.test(event.inputType)) return;
    follow(event.target);
    if (typing && typing.active) {
      event.preventDefault();
      pick(typing.active);
    }
  });
  app.main.addEventListener("change", (event) => {
    if (event.target.matches(TOPIC)) topicPressed(event.target);
  });
  app.main.addEventListener("reset", (event) => {
    const form = event.target;
    if (!form.matches("form[data-compose]")) return;
    say(form, usualHint());
    // The form is put back once its listeners have been told.
    queueMicrotask(() => showRules(form));
  });
}

// topicsHTML is the choice of topic: the site's boards as a group of radio
// buttons, and after them the communities, with the one the reader came from
// chosen, if any.
export function topicsHTML(chosen) {
  const { esc, label } = app;
  const topics = places()
    .map(
      (board) => `
          <label class="topic" title="${esc(label(board.slug))} ${esc(board.description)}">
            <input class="sr-only" type="radio" name="board" value="${esc(board.slug)}"${board.slug === chosen ? " checked" : ""} />
            <span>${esc(placeName(board))}</span>
          </label>`
    )
    .join("");
  const legend = app.communities().length > 0 ? "Topic or university" : "Topic";
  return `
        <fieldset class="field topics">
          <legend class="label">${legend}</legend>
          <p class="hint" id="f-topic-hint" role="status" data-topic-hint>${usualHint()}</p>
          <div class="topic-list" data-topic-list>${topics}
          </div>
        </fieldset>`;
}

// places is everything a post can go to: the boards, and the communities that take
// posts.
function places() {
  return app.boards().concat(app.communities());
}

function usualHint() {
  return app.communities().length > 0 ? HINT_WITH_COMMUNITIES : HINT;
}

// topicRulesHTML is the chosen board's own rules, as the top of the board shows
// them, and its reminder, as the form there does; or nothing for a board without
// either. For a community it is its rules and what its own form says above the
// button.
export function topicRulesHTML(slug) {
  const board = places().find((b) => b.slug === slug);
  if (board && board.community) return communityFormNote() + communityRules(board);
  const rules = board && board.rules
    ? `<details class="board-rules"><summary>Rules for ${app.esc(board.name)}</summary><div class="rules-text">${app.esc(board.rules)}</div></details>`
    : "";
  return rules + app.reminder(slug);
}

// chosenTopic is the slug of the board a form's post would go to, or "" while
// the reader has yet to say.
export function chosenTopic(form) {
  const radio = form.querySelector('input[name="board"]:checked');
  return radio ? radio.value : "";
}

// chooseTopic chooses a board by its slug, if the form offers it.
export function chooseTopic(form, slug) {
  const radio = topics(form).find((topic) => topic.value === slug);
  if (radio) radio.checked = true;
  showRules(form);
}

// settleTopic is called as Post is pressed. A topic typed or pasted into the
// message, and never picked, counts then if it is the only one there and none is
// chosen: "What is a limit? #math" says where it goes as plainly as a button
// does. With two of them there the reader is asked.
export function settleTopic(form) {
  const message = form.querySelector("textarea");
  showEvery(form);
  if (chosenTopic(form)) return;
  const found = [...message.value.matchAll(EVERY_TYPED)]
    .map((match) => ({
      start: match.index + match[1].length,
      end: match.index + match[0].length,
      board: named(match[2]),
    }))
    .filter((topic) => topic.board && !insideMarkup(message.value.slice(0, topic.start)));
  if (found.length === 0 || found.some((topic) => topic.board !== found[0].board)) return;
  if (opensMessage(message, found[0].start)) takeOut(message, found[0].start, found[0].end);
  choose(form, found[0].board);
}

function showRules(form) {
  form.querySelector("[data-topic-rules]").innerHTML = topicRulesHTML(chosenTopic(form));
}

function topics(form) {
  return [...form.querySelectorAll('input[name="board"]')];
}

// meant is the boards a sign asks for: / and # a topic, and @ a community.
function meant(sign) {
  return sign === "@" ? app.communities() : app.boards();
}

// shortNames is what a board answers to in one word, and longNames what it is
// called: a community by the end of its address and the names people use for its
// university, "@ucb" and "@berkeley" alike.
function shortNames(board) {
  return board.community ? [typedName(board), ...(board.community.aliases || [])] : [board.slug];
}

function longNames(board) {
  return (board.community ? [board.name, board.community.full_name] : [board.name]).map((name) => name.toLowerCase());
}

// named is the board a whole typed topic names, by its slug or by its name run
// together: #gradschool and #grad-school are both Grad School.
function named(typed) {
  const word = typed.slice(1).toLowerCase();
  const plain = word.replaceAll("-", "");
  return meant(typed[0]).find(
    (b) => shortNames(b).includes(word) || longNames(b).some((name) => name.replace(/[^\p{L}\p{N}]/gu, "") === plain)
  );
}

// matching is the boards a topic half typed could be: those whose slug, or a
// word of whose name, starts with it.
function matching(sign, word) {
  return meant(sign).filter(
    (b) =>
      startsShort(b, word) || longNames(b).some((name) => name.split(/[^\p{L}\p{N}]+/u).some((part) => part.startsWith(word)))
  );
}

function startsShort(board, word) {
  return shortNames(board).some((name) => name.startsWith(word));
}

// insideMarkup says whether text stops inside a block of code or maths, where a
// / or a # is part of what is written.
function insideMarkup(text) {
  return ["code", "math", "eqn"].some((tag) => text.lastIndexOf(`[${tag}]`) > text.lastIndexOf(`[/${tag}]`));
}

// opensMessage says whether nothing is written before start. A topic there is an
// address rather than part of the post, and is taken out of it.
function opensMessage(message, start) {
  return message.value.slice(0, start).trim() === "";
}

// topicUnderCursor is the topic the reader is typing: the cursor is at the end
// of it, with no more of the word after.
function topicUnderCursor(message) {
  const { value, selectionStart, selectionEnd } = message;
  if (selectionStart !== selectionEnd || /\S/.test(value.charAt(selectionEnd))) return null;
  const before = value.slice(0, selectionEnd);
  const found = BEING_TYPED.exec(before);
  if (!found || insideMarkup(before)) return null;
  return {
    start: selectionEnd - found[1].length,
    end: selectionEnd,
    sign: found[1][0],
    word: found[1].slice(1).toLowerCase(),
  };
}

// follow narrows the topics to the one being typed, or shows them all again.
function follow(message) {
  const form = message.form;
  const topic = topicUnderCursor(message);
  if (!topic || topic.start !== dismissed) dismissed = null;
  const found = topic && dismissed === null ? matching(topic.sign, topic.word) : [];
  if (found.length === 0) {
    if (typing) showEvery(form);
    // A university without a community is said to have none, so that nobody goes
    // on typing its name in other ways.
    const missing = topic && dismissed === null && topic.sign === "@" && app.communities().length > 0;
    if (missing) say(form, NO_COMMUNITY);
    else if (hintOf(form).textContent === NO_COMMUNITY) say(form, usualHint());
    return;
  }
  const before = typing && typing.message === message && typing.start === topic.start ? typing : null;
  const kept = before && before.moved && found.includes(before.active);
  const obvious = topic.word && found.find((b) => startsShort(b, topic.word));
  const byName = topic.word.length >= NAME_LETTERS ? found[0] : null;
  typing = { message, ...topic, found, active: kept ? before.active : obvious || byName || null, moved: Boolean(kept) };
  narrow();
}

// narrow shows only the topics that match, and marks the one Enter picks. The
// list keeps its height meanwhile, so the button under it stays where it is.
function narrow() {
  const { message, found, active } = typing;
  const list = message.form.querySelector("[data-topic-list]");
  if (!list.style.minHeight) list.style.minHeight = `${list.offsetHeight}px`;
  for (const radio of topics(message.form)) {
    const label = radio.closest("label");
    label.hidden = !found.some((b) => b.slug === radio.value);
    label.classList.toggle("active", Boolean(active) && radio.value === active.slug);
  }
  say(message.form, active ? `Press Enter or tap to post in ${placeName(active)}.` : usualHint());
}

function showEvery(form) {
  const narrowed = Boolean(typing);
  typing = null;
  form.querySelector("[data-topic-list]").style.minHeight = "";
  for (const radio of topics(form)) {
    const label = radio.closest("label");
    label.hidden = false;
    label.classList.remove("active");
  }
  if (narrowed) say(form, usualHint());
}

function hintOf(form) {
  return form.querySelector("[data-topic-hint]");
}

// say changes the line above the topics, which is read out as it changes.
function say(form, words) {
  const hint = hintOf(form);
  if (hint.textContent !== words) hint.textContent = words;
}

function pressedWhileTyping(event) {
  if (event.isComposing || event.ctrlKey || event.metaKey || event.altKey || event.shiftKey) return;
  if (!typing || !["ArrowDown", "ArrowUp", "Tab", "Escape"].includes(event.key)) return;
  follow(event.target);
  if (!typing) return;
  if (event.key === "Escape") {
    dismissed = typing.start;
    showEvery(event.target.form);
  } else if (event.key !== "Tab") {
    const { found, active } = typing;
    const step = event.key === "ArrowDown" ? 1 : -1;
    const from = active ? found.indexOf(active) : step > 0 ? -1 : 0;
    typing.active = found[(from + step + found.length) % found.length];
    typing.moved = true;
    narrow();
  } else if (typing.active) {
    pick(typing.active);
  } else {
    return;
  }
  event.preventDefault();
}

// pick chooses the topic being typed, which goes from the message: it was typed
// to find the topic, not to be read.
function pick(board) {
  const { message, start, end } = typing;
  takeOut(message, start, end);
  choose(message.form, board);
}

// topicPressed is a topic chosen by its button. One pressed while its name was
// being typed takes what was typed out of the message, and the cursor goes back
// there, so that a phone's keyboard stays up. A reader choosing with the
// keyboard is left among the topics.
function topicPressed(radio) {
  const { form } = radio;
  const open = typing && typing.message.form === form ? typing : null;
  if (open) takeOut(open.message, open.start, open.end);
  showEvery(form);
  say(form, usualHint());
  showRules(form);
  app.chosen(form);
  if (open && !radio.matches(":focus-visible")) open.message.focus();
}

// topicJustTyped takes a whole topic with a space after it. At the start of the
// message it is an address, "/math how do I…", and the last one typed counts.
// Further on it is part of a sentence, so it stays there, and chooses a topic
// only while none is chosen.
function topicJustTyped(message) {
  const at = message.selectionEnd;
  const before = message.value.slice(0, at);
  const found = JUST_TYPED.exec(before);
  if (!found || insideMarkup(before)) return;
  const start = found.index + found[0].indexOf(found[1]);
  const board = named(found[1]);
  if (!board || start === dismissed) return;
  if (opensMessage(message, start)) {
    message.setRangeText("", start, at, "end");
    choose(message.form, board);
  } else if (!chosenTopic(message.form)) {
    choose(message.form, board);
  }
}

// takeOut removes a topic from the message with one of the spaces round it, and
// leaves the cursor where it was.
function takeOut(message, start, end) {
  const spaced = (start === 0 || /\s/.test(message.value.charAt(start - 1))) && /\s/.test(message.value.charAt(end));
  message.setRangeText("", start, spaced ? end + 1 : end, "end");
}

function choose(form, board) {
  chooseTopic(form, board.slug);
  showEvery(form);
  say(form, `Posting in ${placeName(board)}.`);
  app.chosen(form);
}
