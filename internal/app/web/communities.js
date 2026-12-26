// University communities, such as @MIT: a board for one university, stored as
// "u-mit" and shown at /u/mit/, that anyone can post in and the university has
// nothing to do with. app.js draws its pages as it does any board's. What is here
// is what they say besides: a notice that is always in sight at the top, a line
// above the button that posts, and the four rules every community shares.
//
// The wording was approved as it stands. A community has no crest, colour or
// motto, and nothing by its name that could pass for a mark of approval.

// What this module needs of app.js, given once at start-up (connectCommunities).
let app = null;

export function connectCommunities(helpers) {
  app = helpers;
}

// placeName is what a reader calls the place a post goes: a board by its name, a
// community as it is typed. Unescaped, like any other value from the API.
export function placeName(board) {
  return board.community ? `@${board.name}` : board.name;
}

// typedName is what follows the "@" when a community is typed: its address without
// what every one of them has in front.
export function typedName(board) {
  return board.slug.replace(/^u-/, "");
}

// communityNotice stands under the heading of every page of a community, before
// the rules, whose opening would push it down. It is never folded away or behind
// a button itself.
export function communityNotice(board) {
  return `
    <p class="community-notice"><strong>${app.esc(board.community.full_name)} doesn't run this page</strong> and
      isn't connected with it. ${app.whoCanPost} can post here, so a post doesn't show that its
      writer studies there.</p>`;
}

// communityFormNote goes above the button of every form that posts to one.
export function communityFormNote() {
  return `
        <p class="hint community-form-note">Not run by the university. Anyone can post here, so a post
          doesn't show that its writer studies here. Don't name anyone, or describe them so people
          could tell who they are. Don't say where you'll be and when.</p>`;
}

// communityClosed takes the place of the form while a community takes no posts.
export function communityClosed() {
  return `<p class="locked-note" data-replies-closed><span class="badge locked">closed</span>
      <span>This community takes no new posts at the moment. You can still read it, and report a
        post.</span></p>`;
}

// SHARED_RULES are the rules of every community, and the only place they are
// written down: a community's own page, the posting page and /rules all draw them
// from here.
export const SHARED_RULES = `
        <li><strong>Leave people out of it.</strong> Don't name or describe a student, a teacher or
          anyone else there, even kindly, and don't guess about somebody who has died. You can
          name the head of the whole university, such as its president, vice-chancellor or
          director, about how they run it, but not about their private life, family or looks.
          <em>Why: they can be found in person, and they can't answer an anonymous post.</em></li>
        <li><strong>No threats and no scares, even as a joke.</strong> &ldquo;Don't come to campus
          tomorrow&rdquo; counts. If you have heard of a real danger, call campus security or the
          police. Don't pass it on here, because nobody can check it. <em>Why: nobody can tell
          that it's a joke.</em></li>
        <li><strong>Don't speak for the university.</strong> Don't post anything that looks like an
          official notice, and don't make up news about exams or closures. If you have news, say
          where you read it. <em>Why: people miss exams over a fake notice.</em></li>
        <li><strong>No private meet-ups and no deals.</strong> An event open to everyone, such as an
          open day, is fine. Don't ask anyone to meet you alone or come to your room, don't
          arrange to meet at all if either of you is under 18, and don't buy or sell anything.
          <em>Why: you can't know who is answering, and some readers are 13.</em></li>`;

// communityRules is what "Rules" opens on a community: the shared rules, then any
// of its own, which are a moderator's words, and where to ask about admissions,
// if this site has that board.
export function communityRules(board) {
  const own = board.rules
    ? `<p><strong>Only in ${app.esc(placeName(board))}:</strong></p><p class="own-rules">${app.esc(board.rules)}</p>`
    : "";
  const admissions = app.boards().find((b) => b.slug === "adm");
  const applying = admissions
    ? `<p><strong>Applying to a university?</strong> More people can answer on
        <a href="${app.path(admissions.slug)}">${app.esc(app.label(admissions.slug))}</a>.</p>`
    : "";
  return `<details class="board-rules"><summary>Rules for ${app.esc(placeName(board))}</summary>
      <div class="rules-text community-rules"><ol>${SHARED_RULES}</ol>${own}${applying}
        <p>The <a href="/rules">rules for all of educhan</a> count here too.</p></div></details>`;
}

// communityCards is the home page's list of them, or nothing while there are none.
export function communityCards(communities) {
  if (communities.length === 0) return "";
  const cards = communities
    .map((b) => {
      const { full_name: name } = b.community;
      return `
      <a class="board-card" href="${app.path(b.slug)}">
        <strong>${app.esc(placeName(b))}</strong>
        <small>${name === b.name ? "" : `${app.esc(name)}. `}Not run by the university.</small>
      </a>`;
    })
    .join("");
  return `
    <section aria-labelledby="communities">
      <div class="board-head"><h2 id="communities">University communities</h2></div>
      <div class="board-list">${cards}</div>
    </section>`;
}
