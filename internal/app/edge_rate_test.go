package app

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Behind a load balancer Cloud Armor counts the requests of each address before
// they reach the app (deploy/README.md section 2.10). It counts every one alike,
// where the app's own limit weighs a file a tenth (requestLimiter). So its limit
// has to be the higher of the two, or a class of 200 that the app has room for
// would be turned away in front of it.
func TestCloudArmorLetsAClassOf200OpenTheSiteAtOnce(t *testing.T) {
	script := repositoryFile(t, "deploy/first-deploy.sh")
	found := regexp.MustCompile(`(?m)^ *rate="\$\{EDGE_RATE:-(\d+)\}"$`).FindAllStringSubmatch(script, -1)
	if len(found) != 1 {
		t.Fatalf("deploy/first-deploy.sh sets the default of EDGE_RATE in %d places, want 1", len(found))
	}
	limit, err := strconv.Atoi(found[0][1])
	if err != nil {
		t.Fatal(err)
	}
	files, api := openingRequests(t)
	if class := 200 * (len(files) + len(api)); limit < class {
		t.Errorf("Cloud Armor lets %d requests a minute through from one address, and a class of 200 opening the site makes %d", limit, class)
	}
	if limit < defaultRequestLimit {
		t.Errorf("Cloud Armor lets %d requests a minute through from one address, fewer than the app's own %d", limit, defaultRequestLimit)
	}
	// The guide says what the script does.
	for _, said := range []string{
		fmt.Sprintf("more than %d requests a minute from one address get `429`", limit),
		fmt.Sprintf("`EDGE_RATE=%d`", limit),
	} {
		if !strings.Contains(repositoryFile(t, "deploy/README.md"), said) {
			t.Errorf("deploy/README.md does not say %q", said)
		}
	}
}
