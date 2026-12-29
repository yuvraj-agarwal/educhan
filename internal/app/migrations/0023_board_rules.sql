-- The rules and reminders the board set opens with.
--
-- A board's rules (0005) are its own, on top of the site's, and there are as few as
-- possible: a board has one only where the site's rules do not say plainly enough
-- what could hurt somebody there. None is about an opinion, a tone or how good a
-- post is, and each gives its reason.
--
-- A reminder is a tip shown above the button of the form that starts a thread on
-- the board. It is kept apart from the rules because it is not one: nobody takes
-- a post down for passing it over.
ALTER TABLE boards ADD COLUMN IF NOT EXISTS reminder TEXT NOT NULL DEFAULT '';

-- Only a board without rules is written to, so one whose rules a moderator has
-- written already keeps them, and is given no reminder that might not suit them.
UPDATE boards b
SET rules = s.rules, reminder = s.reminder
FROM (VALUES
    ('math',   'Any level, homework included. Say where you got stuck.', ''),
    ('phys',   'Any level, homework and your own theories included.', ''),
    ('chem',   'Homework is welcome. Type the question out.',
     E'No recipes for drugs, explosives or poisons. How they work and why they''re dangerous is fine.\n'
     'Why: a recipe can kill whoever tries it.'),
    ('bio',    'Think a claim is wrong? Answer it.', ''),
    ('cs',     'Take passwords and keys out of code before you paste it.',
     E'Don''t ask how to break into something that isn''t yours, or show how. Your own machines and security puzzles are fine.\n'
     'Why: breaking in is a crime, even as a joke.'),
    ('eng',    'Every kind of engineering, homework included.', ''),
    ('med',    'Has someone taken too much, or are they in danger? Call the emergency number first.',
     E'1. Leave out anything a patient could be recognised by.\n'
     'Why: they trusted you with it.\n\n'
     '2. Don''t tell a real person what to take, stop taking or ignore. Point them to a doctor. Asking is fine.\n'
     'Why: nobody here can examine them.'),
    ('law',    'Answers here come from students, not from your lawyer.',
     E'In your own case, leave out names, places and case numbers. Published judgments can be discussed by name.\n'
     'Why: the other side can read this too.'),
    ('econ',   'Any school of economics is welcome.',
     E'Don''t push people to put money into something: no tips, signals, referral links or schemes. Arguing about markets is fine.\n'
     'Why: some readers are 13.'),
    ('lit',    'Put spoilers in spoiler tags.', ''),
    ('his',    'Any period, last week included.', ''),
    ('phil',   'You can argue about suicide as an idea. Never suggest it to anyone.', ''),
    ('lang',   'Practise here in the thread. A line in English gets you more answers.', ''),
    ('adm',    'Chances, quotas and affirmative action can all be argued about here.',
     E'Don''t post a whole application essay, yours or anyone''s. A paragraph is fine.\n'
     'Why: UCAS checks every statement against earlier ones, and an essay says who you are.'),
    ('exam',   'Nothing from an exam that somebody still has to sit.', ''),
    ('grad',   'Venting is fine. Leave out who your supervisor and lab are.', ''),
    ('career', 'Name the company, not the person. Take your name off a CV.', ''),
    ('abroad', 'Leave out passport, visa and application numbers.',
     E'Legal routes only: no fake papers, paper marriages or ways to overstay. Asking how to put a mistake right is fine.\n'
     'Why: bad advice here can get someone deported.'),
    ('adv',    'You can say you''re struggling. Leave out names, schools and places.',
     E'No looking for a date or someone to meet.\n'
     'Why: some readers are 13.'),
    ('meta',   'Complaints about educhan and its moderators are welcome.', '')
) AS s (slug, reminder, rules)
WHERE b.slug = s.slug AND b.rules = '';
