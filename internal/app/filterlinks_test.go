package app

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/net/publicsuffix"
)

// TestFilterHoldsAnAddressItDoesNotKnow holds a post with a web address that is
// not on known_sites.txt, however it is written, and publishes one whose
// addresses are all on it, and what only looks like an address.
func TestFilterHoldsAnAddressItDoesNotKnow(t *testing.T) {
	checkSides(t, "hold:"+holdLink, []readingSides{
		{"an address in full", []string{
			"the notes are here: https://madeupnotes.com/calc",
			"https://madeupnotes.top",
			"HTTP://MADEUPNOTES.IN/ has them",
			"get it from ftp://files.madeupnotes.net/pub",
			"hxxps://madeupnotes.zip/a",
			"https//madeup.club has it",
			"http:/madeupnotes.club/a",
			"https:// madeupnotes.club",
			"https :// madeup.club has it",
			"http//:madeup.club has it",
			"https:\\\\madeup.club has it",
			"hxxps[:][//]madeup.club has it",
			"https://https://madeup.club has it",
			"https://en.wikipedia.org/wiki/Entropy is fine but https://madeupnotes.club is better",
			"https://en.wikipedia.org/wiki/Entropy is fine but madeupnotes.com is better",
			"https://madeupnotes.club:8443/a",
			"(https://madeupnotes.club)",
			"https://madeup_notes.madeupsite.py",
			"wss://madeupnotes.madeupsite.io/socket",
			"mongodb://db.madeupsite.com:27017/notes",
			"wss://madeup.live has it",
		}, []string{
			"https://en.wikipedia.org/wiki/Entropy explains it",
			"HTTPS://WWW.KHANACADEMY.ORG/MATH",
			"https://www.youtube.com/watch?v=madeup12345&t=30s",
			"(https://arxiv.org/abs/1706.03762).",
			"https://en.wikipedia.org.",
			"https://en.wikipedia.org:443/wiki/Entropy",
			"http://localhost:3000 works but the deployed one doesn't",
			"http://127.0.0.1:8000/admin and http://[::1]:8000/admin",
			"http://192.168.1.1 is the router's page",
			"http://203.0.113.9/ is in the lab sheet",
			"http://1.1.1.1/ and http://8.8.8.8/ answer",
			"http://server:8080/status gives a 502",
			"the call to https://${HOST}/api returns 404",
			"https://<your-site>/login",
			"why is https:// secure and http:// not",
			"https://-dot-com is nothing",
			"https://.com isn't an address",
			"http://[your-ip]:8000 opens it",
			"n//item.id rounds down",
			"doubt:chemistry.is it scoring",
			"does http work.now it says 404",
			"https://example.com/a?b=c is what the docs use",
			"https://madeup.example/a and http://madeup.test/b",
			"mongodb://localhost:27017/school",
			"file:///home/me/notes.txt",
			"std::cout and a://b",
		}},
		{"a helpline's address", nil, []string{
			"please talk to somebody: https://findahelpline.com/countries/in",
			"https://www.thecalmzone.net/get-support has a chat",
			"if you're in india https://telemanas.mohfw.gov.in/ or 14416",
			"text 988 or go to 988.ca, they answer all night",
			"3114.fr has a chat, and 113.nl if you're dutch",
			"1737.org.nz is free, text them",
			"switchboard.lgbt helped me come out",
			"samaritans.org/how-we-can-help or pieta.ie",
		}},
		{"an address that says it is one", []string{
			"www.madeupnotes.club",
			"www.madeupnotes.club/a",
			"www2.madeupnotes.zip",
			"madeupabcdefghijklmnop.onion",
			"madeupabcdefghijklmnop.onion/a",
			"madeup.i2p has it",
			"magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567",
			"data:image/png;base64,iVBORw0KGgoAAAANSUhEUg",
			"ipfs://bafymadeupmadeupmadeup",
		}, []string{
			"www.wikipedia.org",
			"www. stands for world wide web",
			"wwwhy.me.now",
			"i typed www.google and it opened",
			"1.what.is a cell 2.why.is it small",
			"www.madeupnotes.con",
			"www.madeupnotes",
			"an onion has layers.onion rings too",
			"a magnet: north and south",
			"css takes data:image urls too",
			"how is data sent as png;base64, and why",
			"what does tg:// open",
			"is ipfs safe to use",
			"what opens ipfs://",
		}},
		{"a number for a site", []string{
			"http://240.0.0.1/a",
			"http://user@240.0.0.1",
			"http://240.0.0.1 has it",
			"240.0.0.1/a",
			"240.0.0.1:8080/a",
			"http://4026531841/a",
			"http://0xf0000001/a",
			"http://0xf0.0.0.1/a",
			"0xf0.0.0.1/a",
			"http://036000000001/a",
			"http://[2001:4860:4860::1]/a",
		}, []string{
			"ping 240.0.0.1",
			"240.0.0.1/24 is the subnet",
			"version 1.2.3.4 is out",
			"10.0.0.0/8 and 172.16.0.0/12",
			"192.168.0.1/admin",
			"q 1.2.3.4/5",
			"http://169.254.169.254/latest",
			"it runs on http://0.0.0.0:8000",
			"http://0xmadeup/ is in the sheet",
			"http://1024/a",
			"http://1.2.3.400/ isn't one",
		}},
		{"a site that only looks like one on the list", []string{
			"https://wikipedia.org.madeupnotes.com/a",
			"https://notwikipedia.org",
			"https://wikipedia.madeupnotes.com",
			"https://wikipedia.org:@madeupnotes.com/a",
			"https://wikipedi\u0430.org/a",
			"wikipedi\u0430.org",
			"https://wiki\u200bpedia.org/a",
			"wiki[spoiler]pedia.org[/spoiler]",
			"https://xn--wikipedi-86g.org",
			"https://\u4e2dwikipedia.org/a",
			"\u770b\u8fd9\u91ccen.\u4e2dwikipedia.org",
			"wikipedia.org-a.madeupnotes.com",
			"https://en.wikipedia.org%2emadeupnotes.com/a",
			"https://en.wikipedia.org%00.madeupnotes.com/a",
		}, []string{
			"https://en.m.wikipedia.org/wiki/Entropy",
			"wikipedia.org",
			"wikipedia[.]org",
			"https://wikipedia.org\\@madeupnotes",
		}},
		{"a site known for its front page alone", []string{
			"https://drive.google.com/drive/folders/madeup",
			"drive.google.com/drive/folders/madeup",
			"docs.google.com/document/d/madeup",
			"https://sites.google.com/view/madeup",
			"https://www.google.com/url?q=madeup",
			"google.com/search?q=madeup",
			"reddit.com/r/madeup/comments/abc",
			"https://madeup.medium.com/a",
			"https://madeup.github.io",
			"amazon.com/dp/madeup",
			"reddit.com#madeup",
		}, []string{
			"google.com",
			"https://www.google.com/",
			"drive.google.com won't open for me",
			"i sell on amazon.com",
			"is reddit.com down?",
			"google dot com",
		}},
		{"an address inside another one", []string{
			"https://www.youtube.com/redirect?q=https%3A%2F%2Fmadeupnotes.top",
			"https://www.youtube.com/redirect?q=https%253A%252F%252Fmadeupnotes.top",
			"https://www.youtube.com/redirect?q=madeupnotes.com",
			"https://www.youtube.com/redirect?from=wikipedia.org&q=madeupnotes.com",
			"https://github.com/login?return_to=//madeup.top/a",
			"https://www.youtube.com/redirect?q=https%3A%2F%2Freddit.com%2Fr%2Fmadeup",
			"https://en.wikipedia.org/wiki/https://madeupnotes.top",
			"https://en.wikipedia.org/wiki/Special:Link/www.madeupnotes.top",
		}, []string{
			"https://github.com/madeup/madeupnotes.com",
			"https://en.wikipedia.org/wiki/Amazon.com",
			"https://www.youtube.com/redirect?q=https%3A%2F%2Fen.wikipedia.org",
			"https://www.youtube.com/redirect?q=https%3A%2F%2Fen.wikipedia.org%2Fwiki%2FEntropy",
			"https://en.wikipedia.org/w/index.php?title=Madeup.io",
			"https://www.khanacademy.org/search?page_search_query=vb.net",
			"https://pypi.org/project/zope.interface/",
		}},
		{"a file host, a short link", []string{
			"mega.nz/folder/madeup",
			"mediafire.com/file/madeup/notes.pdf",
			"dropbox.com/s/madeup/notes.pdf",
			"bit.ly/madeup",
			"tinyurl.com/madeup",
			"t.co/madeup",
			"g.co/madeup",
			"pastebin.com/madeup",
			"i.imgur.com/madeup.png",
			"web.archive.org/web/2020/madeup",
			"archive.org/details/madeup",
			"0x0.st/madeup.png",
			"transfer.sh/madeup/notes.pdf",
			"madeup.netlify.app",
			"madeup-notes.web.app",
			"telegra.ph/madeup-12-30",
			"cdn.discordapp.com/attachments/1/2/notes.png",
			"translate.google.com/translate?u=madeup",
		}, nil},
	})
}

// TestFilterReadsAnAddressWithoutItsScheme reads an address typed as people
// type one, by its ending alone where nothing else ends so, and by what stands
// round it where a sentence with a space missed would look the same.
func TestFilterReadsAnAddressWithoutItsScheme(t *testing.T) {
	checkSides(t, "hold:"+holdLink, []readingSides{
		{"an ending nothing else has", []string{
			"madeupnotes.com has the papers",
			"found it on madeupnotes.org.",
			"madeupnotes.com,madeupnotes.org",
			"**madeupnotes.com**",
			"_madeupnotes.com_ has it",
			"\"madeupnotes.com\"",
			"madeupnotes.com!",
			"MadeUpNotes.Com",
			"madeupnotes.co.uk",
			"notes.madeup.co.in is good",
			"madeupnotes.gov.madeup.com",
			"madeupnotes.xyz",
			"madeupnotes.ru",
			"madeupnotes.ai wrote it",
			"found it on madeupnotes.com.then i slept",
			"madeupnotes.com.",
			"madeupnotes.com-a",
			"madeupnotes.com(free)",
			"3dmadeup.com",
			"4815.com",
			"zz.com has them",
			"it's @madeupnotes.com/a",
			"look:madeupnotes.com",
			"madeupnotes.com=good",
			"src/madeupnotes.com",
			"the answers are at self.com/notes",
			"chem.org/notes has them",
		}, []string{
			"khanacademy.org has the papers",
			"ncert.nic.in has the books, and cbse.gov.in the papers",
			"iitb.ac.in and mit.edu and ox.ac.uk",
			"example.com",
			"madeup.example.org",
			"asp.net and vb.net and ml.net",
			"i use node.js, next.js and socket.io",
			"i'm doing B.Com and then M.Com",
			"b.com or bba?",
			"b.com/bba",
			"i got 5.net force is zero",
			"find the total force.net force is ma",
			"i like physical.org chem is hard",
			"finished chem.org was the worst part",
			"et.al",
			".com and .in",
			"a .com or a .org",
			"only @gmail.com addresses",
			"only @madeupschool.org.uk and @ac.in addresses",
			"git clone git@github.com:owner/repo.git",
			"system.net.http in c#",
			"user_name.com",
			"layer.net(x) fails",
			"tt.net.contains(ip) is slow",
			"12.com",
			"physics.is.it really that hard",
			"why was np.int removed",
			"android.net.Uri isn't found",
		}},
		{"an ending that is a word, with something after it", []string{
			"madeup.top/a",
			"madeup.club/",
			"madeup.site?p=notes",
			"madeup.live:8080",
			"madeup.live:81/a",
			"madeup.in/a",
			"madeup.zip/a",
			"madeup.sh/a",
			"madeup.rs/a",
			"madeup.xn--p1ai/a",
			"look at madeup.club#notes",
			"madeup.club\\a",
			"it's at //madeup.top/a",
			"exam.live/a/b",
			"exam.live/paper-2026",
		}, []string{
			"i passed.now/later",
			"img.data/255",
			"kg.cm/s",
			"scripts/build.sh/a",
			"src/main.rs/lib.rs",
			"yes.no/maybe",
			"the exam.in/out",
			"the trip was great.fun/10",
			"the path madeup.host:/home/me is wrong",
			"then call solver.run(12/4)",
			"it stops at lexer.rs:1024",
			"lexer.rs/parser.rs don't build",
			"notes.zip/chapter1 is empty",
			"take solver.data/255",
			"img.data/x/y",
			"args.host/path is empty",
			"call cls.discover(name=x) twice",
			"why is userConfig.build?.external undefined",
			"s.id is null for new users",
		}},
		{"an ending that is a word, on a line of its own", []string{
			"madeup.club",
			"try this one\nmadeup.live\nit's free",
			"madeup.in",
			"- madeup.fun",
			"<madeup.site>",
		}, []string{
			"help.me",
			"i failed\nhelp.now\nplease",
			"main.py",
			"notes.zip",
			"x.site",
			"self.live",
			"no.way.in",
			"rahul.you there?",
			"ok rahul.now",
			"`df.info`",
		}},
		{"an ending that is a word, beside a word for a site", []string{
			"visit madeup.club for the papers",
			"the website madeup.live has the papers",
			"link: madeup.fun has the papers",
			"site - madeup.space and nothing else",
			"madeup.club website is good",
			"the madeup.fun site has them",
			"open the url madeup.store then log in",
			"it's on www. madeup.club but slow",
			"libmadeup.xyz has them",
		}, []string{
			"visit home.now and then",
			"i like this site.class starts at 5",
			"we lost the link.school is closed",
			"my school.website is down",
			"it isn't on the website. gym.today is closed",
		}},
		{"an ending that is a word, after where to go", []string{
			"go to madeup.live",
			"i got mine from madeup.club.",
			"it's on madeup.fun, free",
			"it's called madeup.app",
			"search madeup.space",
			"look at madeup.site and tell me",
			"here: madeup.store",
			"go to madeup.live - it has them",
			"go to MadeUp.Club",
		}, []string{
			"go to school.today",
			"i went to class.today was boring",
			"he is good at maths.science is hard",
			"on monday.school starts",
			"i was at home.sorry",
			"i failed in physics.now",
			"the fee went up to 1200.now",
			"it changes on restart.you must save it",
			"rahul.now and forever",
		}},
		{"an ending that a sentence can't go on from", []string{
			"madeup.in is good",
			"madeup.to has the papers",
			"madeup.me is back",
			"try madeup.so or ask",
			"i use madeup.is.",
			"all papers are on madeup.my",
		}, []string{
			"i did it.so happy",
			"ok.in class 11 we did this",
			"i like maths.is it hard?",
			"trust.me",
			"help.me is all i can say",
			"i don't know what it.is",
			"log.in and then upload it",
			"come.in",
			"we have a test.do we need a pen",
			"i got an a.is that good?",
			"padhai karo.me too",
			"she likes rahul.so, what now",
		}},
		{"a site of three parts", []string{
			"files.madeup.club has it",
			"i use cdn.madeup.live for that",
			"en.madeup.app says so",
		}, []string{
			"please.help.me with this",
			"what.is.this i don't get it",
			"the so.what.now of it",
			"com.madeup.app is the package",
			"org.apache.commons.io isn't found",
			"self.model.fit takes long",
			"window.location.host is empty",
			"user.profile.name = asha",
			"b.sc.in physics",
			"the error is in self.parser.data",
			"if key == \"gnu.sparse.name\":",
			"p.fmt.plus is set",
			"mock.info.called is false",
			"yes.rahul.today i will",
		}},
		{"a name no word looks like", []string{
			"mad-eup.live has it",
			"123madeup.fun has it",
			"madeup4notes.club has it",
			"madeupnotes24.club has it",
		}, []string{
			"part-time.is it worth it",
			"i got it 10th.today is 11th",
			"class12.school is closed",
			"the exam is at 10am.now i sleep",
			"node1.next = node2",
			"5kg.is it heavy",
			"i had covid-19.now i'm fine",
			"6.02 \u00d7 10^23 mol\u207b\u00b9.how many atoms is that",
			"i post one-liners.today it's mitochondria",
			"talk to the school counsellor.you matter",
			"many of us made mistakes in the documents.now we wait",
			"the recipients.you can see them",
			"they did it themselves.you can too",
			"the ending is mysterious.now i want book 2",
			"\u4eca\u5929\u8003\u8bd5\u5f88\u96be.now i sleep",
		}},
	})
}

// TestFilterReadsAnAddressWrittenRoundTheRules reads the ways an address is
// spelled to get past a filter, and publishes the same words where they are
// only words.
func TestFilterReadsAnAddressWrittenRoundTheRules(t *testing.T) {
	checkSides(t, "hold:"+holdLink, []readingSides{
		{"a dot in brackets", []string{
			"madeupnotes[.]com",
			"madeupnotes(.)com/a",
			"madeupnotes [.] com",
			"madeupnotes[dot]com",
			"madeup (dot) club has it",
			"madeup{.}club has it",
			"hxxps[:]//madeupnotes[.]club/a",
			"https[://]madeupnotes[.]club/a",
		}, []string{
			"f[.]g is odd",
			"a[dot]b",
			"put a (dot) in the middle",
			"it's an old company (dotcom era)",
			"what is int nums[] in c",
			"i failed (.",
			"wikipedia[.]org",
		}},
		{"a dot spelled out", []string{
			"madeupnotes dot com",
			"it's madeupnotes dot com slash a",
			"madeupnotes dot co dot uk",
			"files dot madeupnotes dot org",
			"madeupnotes-dot-com",
			"madeupnotes_dot_com",
			"madeupnotesdotcom",
			"madeup dotcom has it",
			"madeup dotorg has it",
			"files dot madeup.club has it",
			"madeupnotes dot club slash a",
			"madeupnotes dot club/a",
			"madeup dot xyz has it",
			"model dot com slash notes",
			"madeupnotes d0t com",
		}, []string{
			"the dot com bubble",
			"a dot com company",
			"every dot com startup of 2000",
			"early dot com stocks",
			"the dot product of a and b",
			"put a dot in the box",
			"end it with a dot",
			"a black dot in the middle of the slide",
			"clone dotnet/runtime first",
			"the dotcom bubble",
			"what does dot net do",
			"should i learn dot net or java",
			"american dotcoms failed in 2000",
			"wikipedia dot org",
			"youtubedotcom",
			"a dot in the middle",
		}},
		{"a dot with blanks", []string{
			"madeupnotes . com",
			"madeupnotes .com/a",
			"madeupnotes. com/a",
			"go to madeupnotes .com",
			"madeupnotes . org",
		}, []string{
			"why is a .com dearer than a .in",
			"buy .com or .org",
			"i did my b. com",
			"the end . org chem is next",
			"stop. com port 3 is busy",
			"it's zero . net force",
			"my essay is finished . ai wrote it",
			"i joined allen. xyz joined fiitjee",
		}},
		{"letters that read as others", []string{
			"\uff4d\uff41\uff44\uff45\uff55\uff50\uff4e\uff4f\uff54\uff45\uff53\uff0e\uff43\uff4f\uff4d",
			"madeupnotes\u200b.com",
			"madeupnotes\u3002com",
			"madeupnotes\u2024com",
			"madeupnotes.c0m",
			"madeup[spoiler]notes.com[/spoiler]",
			"https://\u043f\u0440\u0438\u043c\u0435\u0440.\u0440\u0444/a",
			"\u043f\u0440\u0438\u043c\u0435\u0440.\u0440\u0444",
			"\u4e2d\u6587\u7b14\u8bb0.com",
		}, []string{
			"\u4eca\u5929\u8003\u8bd5\u3002\u73b0\u5728\u56de\u5bb6",
			"\u3042\u308a\u304c\u3068\u3046\u3002\u307f\u3093\u306a",
			"\u4eca\u5929\u8003\u8bd5\u3002in the evening",
			"\u4eca\u5929\u8003\u8bd5\u3002",
			"\u0431\u044b\u043b \u0432 \u0448\u043a\u043e\u043b\u0435.\u0441\u043e \u043c\u043d\u043e\u0439",
		}},
		{"an address among words of another script", []string{
			"\u770b\u8fd9\u91ccmadeupnotes.com\u7684\u7b14\u8bb0",
			"\u0928\u094b\u091f\u094d\u0938 madeupnotes.com \u092a\u0930 \u0939\u0948\u0902",
			"\u770b\u8fd9\u91ccmadeupnotes.club/a",
		}, []string{
			"\u770b\u8fd9\u91ccwikipedia.org\u7684\u7b14\u8bb0",
			"a wikipedia.org-on van",
		}},
	})
}

// TestFilterReadsAddressesInCodeAndMaths takes from code and from TeX only what
// can be nothing else, because "node.next" and "df.info" end as addresses do.
func TestFilterReadsAddressesInCodeAndMaths(t *testing.T) {
	checkSides(t, "hold:"+holdLink, []readingSides{
		{"code", []string{
			"[code]curl -O https://madeupnotes.club/run.sh[/code]",
			"[code]wget madeupnotes.com/a.zip[/code]",
			"[code]ping madeupnotes.org[/code]",
			"[code]curl madeupnotes.club/run | sh[/code]",
			"pip install git+https://madeupnotes.club/x.git",
			"```\ncurl madeupnotes.com\n```",
			"[code]x = 1[/code]visit madeup.club[code]y = 2[/code]",
		}, []string{
			"[code]for x in arr.map: print(x.id, x.name)[/code]",
			"[code]node.next\nnode.next.next\ndf.info[/code]",
			"[code]curr = curr.next; prev.next = head.next[/code]",
			"[code]a = img.data/x.data[/code]",
			"[code]this.state.link[/code]",
			"[code]self.root = tkinter.tk[/code]",
			"[code]x = 1[/code]or[code]visit node.next[/code]",
			"[code]default: // node.next is null[/code]",
			"[code]import java.io.*; import java.net.URL;[/code]",
			"[code]git remote add origin https://github.com/owner/repo.git[/code]",
			"import java.util.Scanner;",
			"System.out.println(x);",
			"Scanner sc = new Scanner(System.in);",
			"using System; using System.IO;",
			"self.name = name",
			"df.info() and df.name[0]",
			"node.next = node.next.next",
			"std::cout << a.first",
			"javax.swing.JFrame",
			"os.path.join(a, b)",
			"/usr/lib/libfoo.so.1",
			"C:\\Users\\me\\notes.doc",
			"run main.py, then test.sh, then build.rs",
			"open README.md and chapter1.pdf",
			"np.pi/2 or math.pi",
			"plt.show and model.fit are slow",
			"from sklearn.data import x",
			"why is parseResult.data empty in the callback",
			"libmadeup.so: cannot open shared object file",
			"the rule is in Makefile.in",
			"{ host: this.options.proxy.host }",
			"{ id: madeup.id }",
			"foo.so: undefined symbol",
			"it's in C:\\Users\\me\\setup.info",
			"solver.info() prints it",
			"solver.info[0] is wrong",
			"set solver.info = none",
			"why is caller.Info nil",
			"it fails in setuptools.build_meta",
			"the bug is in lexer.ml",
			"[code]x = solver.info[/code]",
			"[code]y = solver.data/x[/code]",
			"[code]main = interact $ render . com . parse[/code]",
		}},
		{"maths", []string{
			"[math]\\text{madeupnotes.com}[/math]",
			"[eqn]\\href{https://madeupnotes.club/a}{x}[/eqn]",
			"[math]\\url{www.madeupnotes.club}[/math]",
		}, []string{
			"[math]a.b = |a||b|\\cos\\theta[/math]",
			"[math]3.14 \\cdot x.in + y.to/z[/math]",
			"[math]\\text{see en.wikipedia.org}[/math]",
		}},
	})
}

// TestFilterDoesNotTakeAMissedSpaceForAnAddress publishes the degrees,
// initials, units, numbers and missed spaces ordinary posts are full of.
func TestFilterDoesNotTakeAMissedSpaceForAnAddress(t *testing.T) {
	checkSides(t, "hold:"+holdLink, []readingSides{{"what only looks like one", nil, []string{
		"i did B.Tech at IIT, then an M.Sc. and a Ph.D",
		"J.K. Rowling, R.D.Sharma, H.C.Verma, A.P.J. Abdul Kalam",
		"e.g. this, i.e. that, etc.so on",
		"10.30am to 5.pm, 3.14, 2.5.1, fig.2.3, v2.0.1",
		"Sr.No 5, Roll.No 12, Q.No. 4, S.No",
		"kg.m/s, N.m, J/mol.K, mol.L, kcal.mol",
		"U.S.A and U.K and the a.m. bus",
		"St.John's, Dr.Rao, Mr.Das and Prof.Iyer",
		"CuSO4.5H2O and BF3.NH3 and E.coli",
		"what...in the world",
		"i passed.Now what",
		"i wrote my essay.AI can't do that",
		"i passed.now what do i do",
		"it changed the whole system.ai can't do that",
		"we have a test.today i slept late",
		"exam on monday.school is closed",
		"ho gaya.ab kya karu, bata.do yaar, kar.na",
		"no phone.no games.no tv",
		"he said no.my bad",
		"it's boring.life is hard",
		"and/or, he/she, 24/7, km/h",
		"wait..in class?",
		"the wi.fi is down",
		"a.k.a the best, w.r.t. x, p.s. thanks",
		"Art.21 and Sec.377 of the act",
		"ch.3 and ex.4 and ques.no 5",
		"doi: 10.1021/acs.madeup.8b00754.is it cited right?",
		"i opened madeup.pdf.now it's blank",
		"my project.zip.how do i open it",
		"95% in maths, 80%",
	}}})
}

// TestFilterReadsAddressesInEveryField reads the subject and the name as it
// does the body, and leaves what is worse for the rules before it.
func TestFilterReadsAddressesInEveryField(t *testing.T) {
	for _, c := range []struct {
		in   contentInput
		want string
	}{
		{contentInput{Subject: "madeupnotes.com"}, "hold:" + holdLink},
		{contentInput{Name: "madeupnotes.com", Body: "hello"}, "hold:" + holdLink},
		{contentInput{Subject: "madeupnotes.club", Body: "hello"}, "hold:" + holdLink},
		{contentInput{Subject: "khanacademy.org", Name: "J.K", Body: "is good"}, "publish"},
		{contentInput{Body: "wa.me/madeup and madeupnotes.com"}, "block:" + ruleContact},
		{contentInput{Body: "i will bring a gun to school, madeupnotes.com"}, "hold:" + holdThreat},
		{contentInput{Body: "asl? we should talk privately on madeupnotes.com"}, "hold:" + holdGrooming},
	} {
		if got := verdictName(checkContent(c.in, false)); got != c.want {
			t.Errorf("%+v: got %s, want %s", c.in, got, c.want)
		}
	}
}

// TestFilterKnowsNoPlaceForAnyonesFiles holds what known_sites.txt must never
// come to list: places where anyone can put a file, a picture or a page and send
// a link to it, links that hide where they lead, and copies of other people's
// pages. Some belong to a site that is listed for the rest of what it has.
func TestFilterKnowsNoPlaceForAnyonesFiles(t *testing.T) {
	for kind, addresses := range map[string]string{
		"files": `
			drive.google.com/file/d/madeup/view storage.googleapis.com/madeup/a.jpg storage.cloud.google.com/madeup/a.jpg
			console.cloud.google.com/storage/browser/madeup 1drv.ms/u/madeup onedrive.live.com/?id=madeup
			madeup.sharepoint.com/a www.icloud.com/iclouddrive/madeup www.dropbox.com/s/madeup/a.zip mega.nz/file/madeup
			www.mediafire.com/file/madeup we.tl/t-madeup app.box.com/s/madeup www.terabox.com/s/madeup gofile.io/d/madeup
			pixeldrain.com/u/madeup files.catbox.moe/madeup.jpg madeup.s3.amazonaws.com/a.jpg s3.amazonaws.com/madeup/a.jpg
			madeup.blob.core.windows.net/a.jpg madeup.r2.dev/a.jpg madeup.digitaloceanspaces.com/a.jpg ipfs.io/ipfs/madeup
			archive.org/details/madeup zenodo.org/records/1`,
		"pictures": `
			imgur.com/a/madeup i.imgur.com/madeup.jpg ibb.co/madeup postimg.cc/madeup prnt.sc/madeup
			www.flickr.com/photos/madeup photos.google.com/share/madeup photos.app.goo.gl/madeup
			www.icloud.com/sharedalbum/madeup i.redd.it/madeup.jpg pbs.twimg.com/media/madeup
			cdn.discordapp.com/attachments/1/2/a.jpg user-images.githubusercontent.com/1/a.jpg`,
		"documents, forms and notebooks": `
			docs.google.com/document/d/madeup/edit docs.google.com/forms/d/e/madeup/viewform forms.gle/madeup
			forms.office.com/r/madeup forms.microsoft.com/r/madeup customervoice.microsoft.com/a.aspx?id=madeup
			www.notion.so/madeup madeup.notion.site/a
			www.scribd.com/document/1/madeup www.slideshare.net/madeup issuu.com/madeup www.academia.edu/1/madeup
			madeup.academia.edu www.overleaf.com/read/madeup prezi.com/view/madeup www.canva.com/design/madeup/view
			colab.research.google.com/drive/madeup nbviewer.org/github/madeup/a.ipynb
			nbviewer.jupyter.org/github/madeup/a.ipynb datalore.jetbrains.com/notebook/madeup etherpad.wikimedia.org/p/madeup`,
		"pasted text": `
			pastebin.com/madeup rentry.co/madeup justpaste.it/madeup telegra.ph/madeup paste.ee/p/madeup
			paste.ubuntu.com/p/madeup pastebin.ubuntu.com/p/madeup paste.mozilla.org/madeup paste.apache.org/madeup
			paste.fedoraproject.org/paste/madeup httpbin.org/base64/bWFkZXVw`,
		"short links": `
			bit.ly/madeup tinyurl.com/madeup t.co/madeup goo.gl/madeup g.co/madeup cutt.ly/madeup is.gd/madeup rb.gy/madeup
			lnkd.in/madeup aka.ms/madeup amzn.to/madeup linktr.ee/madeup www.google.com/url?q=madeup`,
		"copies of other pages": `
			web.archive.org/web/2020/madeup archive.ph/madeup translate.google.com/translate?u=madeup madeup.translate.goog/a
			webcache.googleusercontent.com/search?q=madeup www.google.com/search?q=madeup www.bing.com/images/search?q=madeup`,
		"pages and apps": `
			sites.google.com/view/madeup madeup.github.io madeup.gitlab.io madeup.readthedocs.io madeup.readthedocs.org
			madeup.wordpress.com madeup.blogspot.com
			medium.com/@madeup/a madeup.substack.com/p/a madeup.wixsite.com/a madeup.weebly.com madeup.vercel.app
			madeup.netlify.app madeup.pages.dev madeup.workers.dev madeup.web.app madeup.firebaseapp.com madeup.herokuapp.com
			madeup.visualstudio.com apex.oracle.com/pls/apex/madeup replit.com/@madeup/a codepen.io/madeup/pen/a
			play.tailwindcss.com/madeup play.unity.com/mg/other/madeup huggingface.co/spaces/madeup/a
			editor.p5js.org/madeup/full/a preview.p5js.org/madeup/embed/a madeup.streamlit.app madeup.supabase.co/a
			madeup.netlify.com madeup.heroku.com madeup.expo.app testflight.apple.com/join/madeup
			buy.stripe.com/madeup chat.openai.com/share/madeup chatgpt.com/share/madeup copilot.microsoft.com/shares/madeup`,
		"what people post": `
			www.reddit.com/r/madeup www.instagram.com/p/madeup x.com/madeup/status/1 www.tiktok.com/@madeup/video/1
			www.pinterest.com/madeup www.tumblr.com/madeup www.twitch.tv/madeup vimeo.com/1`,
	} {
		for _, address := range strings.Fields(addresses) {
			if verdictName(bodyVerdict("https://"+address)) == "publish" {
				t.Errorf("%s: https://%s goes up as an address of a site we know", kind, address)
			}
		}
	}
}

// TestFilterKnowsTheAddressesOnOurPages publishes a post that passes on an
// address from educhan's own pages, or that of a university with a community.
func TestFilterKnowsTheAddressesOnOurPages(t *testing.T) {
	addresses := map[string]string{"https://educhan.org/exam/thread/398#p412": "a post"}
	for _, u := range universities {
		addresses["https://www."+u.Domain+"/admissions"] = "communities.go"
	}
	inPage := regexp.MustCompile(`https?://[a-z0-9.-]+\.[a-z]+[^"'\x60 <>)\\]*`)
	found := 0
	err := fs.WalkDir(webFS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(path, "lib/") {
			return err
		}
		body, err := fs.ReadFile(webFS(), path)
		for _, address := range inPage.FindAllString(string(body), -1) {
			addresses[address] = path
			found++
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if found < 10 {
		t.Errorf("found %d addresses on the pages, and the helplines alone have more", found)
	}
	for address, from := range addresses {
		if v := bodyVerdict("this one helped: " + address); v.Outcome != contentPublish {
			t.Errorf("%s, from %s, got %s, want publish", address, from, verdictName(v))
		}
	}
}

// TestKnownSitesAreTidy holds known_sites.txt to entries that each say something
// the others don't, with an ending that exists.
func TestKnownSitesAreTidy(t *testing.T) {
	list, err := parseKnownSites(knownSitesFile)
	if err != nil {
		t.Fatal(err)
	}
	// under is the listed site that domain is a part of, if any.
	under := func(domain string) string {
		for {
			var found bool
			if _, domain, found = strings.Cut(domain, "."); !found || list.sites[domain] {
				return domain
			}
		}
	}
	// The first labels of namespaces whose registries check who applies.
	checked := setOf(`edu gov mil int ac res nic ernet police nhs sch govt go gc ed gob gouv gv`)
	for domain := range list.sites {
		if site := under(domain); site != "" {
			t.Errorf("%s is listed, and so is %s, with everything under it", domain, site)
		}
		first, _, _ := strings.Cut(domain, ".")
		if suffix, _ := publicsuffix.PublicSuffix(domain); suffix == domain && !checked[first] {
			t.Errorf("anyone can have a site under %s, and all of them are listed", domain)
		}
	}
	for domain := range list.fronts {
		if site := under(domain); site != "" {
			t.Errorf("%s is listed for its front page, and %s with everything under it", domain, site)
		}
	}
	for domain := range list.except {
		if under(domain) == "" {
			t.Errorf("!%s takes back nothing: no site above it is listed", domain)
		}
	}
	for _, domains := range []map[string]bool{list.sites, list.fronts, list.except} {
		for domain := range domains {
			if suffix, known := publicsuffix.PublicSuffix(domain); !known && !strings.Contains(suffix, ".") {
				t.Errorf("%s has an ending that doesn't exist", domain)
			}
			if strings.Count(domain, ".") > 3 {
				t.Errorf("%s has more than the four labels that known counts on", domain)
			}
		}
	}
}

// TestKnownSitesAreRead reads each kind of entry, and refuses what is none.
func TestKnownSitesAreRead(t *testing.T) {
	list, err := parseKnownSites("# notes.example.com\nmadeup.org  ac.madeup # a comment\n\nmadeup.com/ !paste.madeup.org")
	if err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string][2]bool{
		"madeup.org": {true, true}, "a.b.c.d.madeup.org": {true, true}, "college.ac.madeup": {true, true},
		"madeup.com": {false, true}, "www.madeup.com": {false, true}, "a.madeup.com": {false, false},
		"paste.madeup.org": {false, false}, "a.paste.madeup.org": {false, false},
		"notes.example.com": {false, false}, "notmadeup.org": {false, false}, "madeup": {false, false},
	} {
		for i, front := range []bool{false, true} {
			if got := list.knows(host, front); got != want[i] {
				t.Errorf("%s, front page %v: known %v, want %v", host, front, got, want[i])
			}
		}
	}
	for _, source := range []string{
		"https://madeup.org", "madeup.org/notes", "*.madeup.org", "MADEUP.org", "!madeup.org/", "madeup..org",
		"madeup.org madeup.org", "madeup.org\nmadeup.org/", "madeup.org/ madeup.org", "!a.madeup.org a.madeup.org",
	} {
		if _, err := parseKnownSites(source); err == nil {
			t.Errorf("%q is read as a list", source)
		}
	}
}

// TestFilterReadsAddressesQuickly holds the time that reading a post's addresses
// takes. They are read one character after another in Go, which
// TestFilterCostIsBounded can only take the reader's own word for, so what read
// the rest of the post at every label would go unnoticed there. These are posts
// of nothing but what is read as an address and is none, or is a known one. The
// slowest take 25 times as long as folding their text, with the race detector or
// without it, and one that read on to the end each time took from 90 to 330.
func TestFilterReadsAddressesQuickly(t *testing.T) {
	const most = 60
	quickest := func(do func()) time.Duration {
		best := time.Hour
		for range 5 {
			start := time.Now()
			do()
			best = min(best, time.Since(start))
		}
		return best
	}
	longLabel := ""
	for c := rune(0x4e00); utf8.RuneCountInString(longLabel) < maxBodyLen-2; c++ {
		longLabel += string(c)
	}
	longLine := strings.Repeat("•", maxBodyLen/2) + strings.Repeat("madeup.fun ", maxBodyLen/2/len("madeup.fun "))
	for _, unit := range []string{
		"%2f", "%3a", "https:", "http://a@", "ab.", "éa.", "www.", "a[.]b", "a dot b ", "\u33c2a", "日本。",
		"en.wikipedia.org/a.b.com ", "x_y-", "1.2.", "[math]a.b[/math]", "[code]a.b[/code]", "a." + longLabel, longLine,
	} {
		body := strings.Repeat(unit, maxBodyLen/utf8.RuneCountInString(unit))
		f := scanField(fieldBody, body, markupReadings(body))
		if f.unknownAddress() {
			t.Errorf("%.20q over and over has an address, and is read no further than that", unit)
		}
		folding := quickest(func() { plainView(body, nil) })
		if reading := quickest(func() { f.unknownAddress() }); reading > most*folding {
			t.Errorf("%.20q over and over takes %v to read for addresses, %d times the %v that folding it takes, more than %d",
				unit, reading, reading/folding, folding, most)
		}
	}
}
