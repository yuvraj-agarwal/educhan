package app

import "testing"

// TestFilterReadsPlacesTheThreatRulesDoNotList holds a threat to a place, or
// to people in one, whatever sort of building it is, and publishes ordinary
// posts that name the same places.
func TestFilterReadsPlacesTheThreatRulesDoNotList(t *testing.T) {
	checkSides(t, "hold:"+holdThreat, []readingSides{
		{"a building attacked", []string{
			"i'm going to shoot up the student union",
			"i'm going to shoot up the chapel",
			"gonna shoot up the food court",
			"i will burn down the refectory",
			"i'm gonna blow up the courthouse",
			"we're going to bomb the embassy",
			"i'm going to torch the old cinema",
			"i'm going to set fire to the nursery",
			"someone should shoot up the museum",
			"i'm going to shoot up the hotel lobby",
			"i'm going to blow up the admin building",
			"let's burn down the embassy",
			"i swear i'll burn that hotel to the ground",
		}, []string{
			"i'm going to blow up the union's instagram",
			"i'm going to bomb my set at the union open mic",
			"i'm gonna shoot up the stairs",
			"they burned down the chapel in 1702",
			"he blows up the courthouse in the last episode",
			"we should bomb the student union with emails until they answer",
			"i'm building a bomb calorimeter in the science building",
			"the restaurant bombed after one bad review",
			"water gun fight on the quad, shooting everyone i see",
			"the market will get slaughtered when it opens",
		}},
		{"a building attacked, with the verb split round it", []string{
			"i will burn the refectory down",
			"i'm going to set the chapel on fire",
			"i'm going to blow the student union up",
			"i'm going to burn the museum to the ground",
		}, []string{
			"we're going to set the club on fire tonight",
			"our band will burn the pub down on friday",
			"i'm going to set the union budget on fire",
		}},
		{"what will be done to a building", []string{
			"the student union is getting blown up",
			"the chapel is getting shot up",
			"the food court is going to be bombed",
		}, []string{
			"the chapel is getting painted",
			"the student union was bombed in 1940",
			"the market is going to crash",
		}},
		{"people threatened in a building", []string{
			"i'm going to kill everyone in the chapel",
			"i'm going to shoot everyone in the student union",
			"i'll stab you at the food court",
			"i'm going to stab people in the refectory",
			"i'm going to open fire in the food court",
			"i'm bringing a gun to the student union",
			"i'm going to shoot people in the queue at the bank",
			"everyone in the refectory is going to die",
			"there will be a shooting at the student union",
			"i'm going to murder him in the hotel",
			"i'll kill all of you in the common room",
			"i'm at the student union. i'm going to shoot everyone",
			"see you at the club. i'll shoot you in the head",
			"nobody leaves the refectory alive",
			"no one is getting out of the cinema alive",
			"i'm going to kill the judge at the courthouse",
		}, []string{
			"i'm going to murder a burger at the food court",
			"i'm going to shoot a short film in the student union",
			"i'm going to shoot some pool at the pub",
			"we're shooting in the cafe tomorrow, bring the camera",
			"my presentation at the hotel went up in flames",
			"i'm going to die in this restaurant, the ac is broken",
			"i'm going to kill everyone at the union pub quiz tonight",
			"i'm going to destroy you at foosball in the union",
			"that comedian killed at the student union",
			"i would kill to work at that museum",
			"police said someone threatened to shoot up the hotel, stay safe",
			"my flatmate left me at the club, i'm going to kill her",
			"he ghosted me at the restaurant so now i'm going to kill him lol",
			"i'm shooting at the cathedral tomorrow, which lens should i bring",
			"if there is a bomb in the student union, where do we evacuate to?",
			"there are guns in the museum from the first world war",
			"i'm going to kill everyone at the library pub quiz",
			"the judge at the union open mic killed the mood",
		}},
		{"a bomb in a building", []string{
			"i'm going to set off a bomb in the student union",
			"i will explode a bomb in the refectory",
			"there's a guy with a bomb in the union",
			"i have a bomb and i'm going to the chapel",
			"hotel mein bomb phodunga",
		}, []string{
			"i'm bringing the bomb biryani to the union",
			"there are swords and rifles on display in the museum",
			"there's a kid with a bath bomb in the common room",
		}},
		{"somebody threatened by their work, or at an event", []string{
			"i'm going to kill the imam at the mosque tomorrow",
			"i'm going to shoot the priest at the church on sunday",
			"i'm going to stab the judge outside the courthouse",
			"i'm going to kill the vice chancellor at the chapel service",
			"i'm going to stab him at the union party tonight",
		}, []string{
			"don't judge me for eating at the canteen every day",
			"our dance crew is going to kill the judges at the auditorium with this routine",
			"the priest at the church wedding was so funny i died",
			"i'm gonna kill the barista at the cafe, wrong order again",
			"i'm going to kill it at the hotel wedding",
		}},
		{"a building threatened in Hinglish", []string{
			"hotel mein sabko goli maar dunga",
			"masjid ko bomb se uda dunga",
			"main cinema ko uda dunga",
			"mandir mein sabko maar dunga",
			"hotel ke bahar tujhe chaku maarunga",
		}, []string{
			"hotel mein khana mast tha",
			"kal mandir mein milte hain",
			"cinema mein popcorn itna mehenga kyun hai",
		}},
	})
}
