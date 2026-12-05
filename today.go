// today.go is a Go port of Andrew6rant/Andrew6rant today.py.
// It runs once per invocation, the same way `python today.py` does.
// The daily schedule stays outside the program, in GitHub Actions:
// cron "0 4 * * *" runs this program, then commits the updated SVG files.
//
// Required environment variables: ACCESS_TOKEN, USER_NAME.
// Reads and writes, relative to the working directory:
//
//	cache/<sha256(USER_NAME)>.txt
//	cache/repository_archive.txt
//	dark_mode.svg
//	light_mode.svg
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const andrewOwnerID = "MDQ6VXNlcjU3MzMxMTM0"

var (
	userName   string
	authHeader string
	ownerID    string
	queryCount = map[string]int{
		"user_getter":       0,
		"follower_getter":   0,
		"graph_repos_stars": 0,
		"recursive_loc":     0,
		"graph_commits":     0,
		"loc_query":         0,
	}
	queryCountOrder = []string{
		"user_getter",
		"follower_getter",
		"graph_repos_stars",
		"recursive_loc",
		"graph_commits",
		"loc_query",
	}
)

func main() {
	token := os.Getenv("ACCESS_TOKEN")
	userName = os.Getenv("USER_NAME")
	authHeader = "token " + token

	fmt.Println("Calculation times:")

	userData, userTime := perfCounter(func() any {
		id, created, err := userGetter(userName)
		if err != nil {
			panic(err)
		}
		return []any{id, created}
	})
	pair := userData.([]any)
	ownerID = pair[0].(string)
	accDate := pair[1].(string)
	_ = accDate
	formatter("account data", userTime, nil, 0)

	ageData, ageTime := perfCounter(func() any {
		return dailyReadme(time.Date(2002, 7, 5, 0, 0, 0, 0, time.Local))
	})
	formatter("age calculation", ageTime, nil, 0)

	locResult, locTime := perfCounter(func() any {
		out, err := locQuery([]string{"OWNER", "COLLABORATOR", "ORGANIZATION_MEMBER"}, 7, false, nil, nil)
		if err != nil {
			panic(err)
		}
		return out
	})
	totalLoc := locResult.([]any)
	if totalLoc[3].(bool) {
		formatter("LOC (cached)", locTime, nil, 0)
	} else {
		formatter("LOC (no cache)", locTime, nil, 0)
	}

	commitResult, commitTime := perfCounter(func() any {
		n, err := commitCounter(7)
		if err != nil {
			panic(err)
		}
		return n
	})
	commitData := commitResult.(int)

	starResult, starTime := perfCounter(func() any {
		n, err := graphReposStars("stars", []string{"OWNER"}, nil)
		if err != nil {
			panic(err)
		}
		return n
	})
	starData := starResult.(int)

	repoResult, repoTime := perfCounter(func() any {
		n, err := graphReposStars("repos", []string{"OWNER"}, nil)
		if err != nil {
			panic(err)
		}
		return n
	})
	repoData := repoResult.(int)

	contribResult, contribTime := perfCounter(func() any {
		n, err := graphReposStars("repos", []string{"OWNER", "COLLABORATOR", "ORGANIZATION_MEMBER"}, nil)
		if err != nil {
			panic(err)
		}
		return n
	})
	contribData := contribResult.(int)

	followerResult, followerTime := perfCounter(func() any {
		n, err := followerGetter(userName)
		if err != nil {
			panic(err)
		}
		return n
	})
	followerData := followerResult.(int)
	_ = followerTime

	// Several repositories that were contributed to have since been deleted.
	// This archive is only applied for Andrew6rant's account id.
	if ownerID == andrewOwnerID {
		archived, err := addArchive()
		if err != nil {
			panic(err)
		}
		for i := 0; i < len(totalLoc)-1; i++ {
			totalLoc[i] = totalLoc[i].(int) + archived[i]
		}
		contribData += archived[4]
		commitData += archived[3]
	}

	for i := 0; i < len(totalLoc)-1; i++ {
		totalLoc[i] = commaInt(totalLoc[i].(int))
	}
	locStrings := []string{totalLoc[0].(string), totalLoc[1].(string), totalLoc[2].(string)}

	if err := svgOverwrite("dark_mode.svg", ageData.(string), commitData, starData, repoData, contribData, followerData, locStrings); err != nil {
		panic(err)
	}
	if err := svgOverwrite("light_mode.svg", ageData.(string), commitData, starData, repoData, contribData, followerData, locStrings); err != nil {
		panic(err)
	}

	total := userTime + ageTime + locTime + commitTime + starTime + repoTime + contribTime
	fmt.Print(
		"\033[F\033[F\033[F\033[F\033[F\033[F\033[F\033[F",
		fmt.Sprintf("%-21s", "Total function time:"),
		fmt.Sprintf("%11s", fmt.Sprintf("%.4f", total)),
		" s \033[E\033[E\033[E\033[E\033[E\033[E\033[E\033[E",
	)

	sum := 0
	for _, name := range queryCountOrder {
		sum += queryCount[name]
	}
	fmt.Println("Total GitHub GraphQL API calls:", fmt.Sprintf("%3d", sum))
	for _, name := range queryCountOrder {
		fmt.Printf("%-28s %6d\n", "   "+name+":", queryCount[name])
	}
}

func dailyReadme(birthday time.Time) string {
	now := time.Now()
	years, months, days := calendarDiff(now, birthday)
	suffix := ""
	if months == 0 && days == 0 {
		suffix = " 🎂"
	}
	return fmt.Sprintf("%d %s, %d %s, %d %s%s",
		years, "year"+formatPlural(years),
		months, "month"+formatPlural(months),
		days, "day"+formatPlural(days),
		suffix)
}

func calendarDiff(now, birth time.Time) (years, months, days int) {
	years = now.Year() - birth.Year()
	months = int(now.Month()) - int(birth.Month())
	days = now.Day() - birth.Day()
	if days < 0 {
		months--
		prev := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).AddDate(0, 0, -1)
		days += prev.Day()
	}
	if months < 0 {
		years--
		months += 12
	}
	return years, months, days
}

func formatPlural(unit int) string {
	if unit != 1 {
		return "s"
	}
	return ""
}

func queryCountInc(name string) {
	queryCount[name]++
}

func perfCounter(fn func() any) (any, float64) {
	start := time.Now()
	out := fn()
	return out, time.Since(start).Seconds()
}

func formatter(queryType string, difference float64, functReturn any, whitespace int) any {
	fmt.Printf("%-23s", "   "+queryType+":")
	if difference > 1 {
		fmt.Printf("%12s\n", fmt.Sprintf("%.4f", difference)+" s ")
	} else {
		fmt.Printf("%12s\n", fmt.Sprintf("%.4f", difference*1000)+" ms")
	}
	if whitespace != 0 {
		text := commaAny(functReturn)
		if utf8.RuneCountInString(text) < whitespace {
			text += strings.Repeat(" ", whitespace-utf8.RuneCountInString(text))
		}
		return text
	}
	return functReturn
}

func graphql(funcName, query string, variables map[string]any) (map[string]any, int, []byte, error) {
	body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		return nil, 0, nil, err
	}
	req, err := http.NewRequest(http.MethodPost, "https://api.github.com/graphql", bytes.NewReader(body))
	if err != nil {
		return nil, 0, nil, err
	}
	req.Header.Set("authorization", authHeader)
	req.Header.Set("content-type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, nil, err
	}
	if resp.StatusCode != 200 {
		return nil, resp.StatusCode, raw, fmt.Errorf("%s has failed with a %d %s %v", funcName, resp.StatusCode, string(raw), queryCount)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, resp.StatusCode, raw, err
	}
	return parsed, resp.StatusCode, raw, nil
}

func dataObj(parsed map[string]any) map[string]any {
	data, _ := parsed["data"].(map[string]any)
	return data
}

func userGetter(username string) (string, string, error) {
	queryCountInc("user_getter")
	query := `
    query($login: String!){
        user(login: $login) {
            id
            createdAt
        }
    }`
	parsed, _, _, err := graphql("user_getter", query, map[string]any{"login": username})
	if err != nil {
		return "", "", err
	}
	user := dataObj(parsed)["user"].(map[string]any)
	return user["id"].(string), user["createdAt"].(string), nil
}

func followerGetter(username string) (int, error) {
	queryCountInc("follower_getter")
	query := `
    query($login: String!){
        user(login: $login) {
            followers {
                totalCount
            }
        }
    }`
	parsed, _, _, err := graphql("follower_getter", query, map[string]any{"login": username})
	if err != nil {
		return 0, err
	}
	user := dataObj(parsed)["user"].(map[string]any)
	followers := user["followers"].(map[string]any)
	return int(followers["totalCount"].(float64)), nil
}

// graphCommits is the Python graph_commits function. The original main never calls it.
func graphCommits(startDate, endDate string) (int, error) {
	queryCountInc("graph_commits")
	query := `
    query($start_date: DateTime!, $end_date: DateTime!, $login: String!) {
        user(login: $login) {
            contributionsCollection(from: $start_date, to: $end_date) {
                contributionCalendar {
                    totalContributions
                }
            }
        }
    }`
	parsed, _, _, err := graphql("graph_commits", query, map[string]any{
		"start_date": startDate,
		"end_date":   endDate,
		"login":      userName,
	})
	if err != nil {
		return 0, err
	}
	user := dataObj(parsed)["user"].(map[string]any)
	col := user["contributionsCollection"].(map[string]any)
	cal := col["contributionCalendar"].(map[string]any)
	return int(cal["totalContributions"].(float64)), nil
}

func graphReposStars(countType string, ownerAffiliation []string, cursor any) (int, error) {
	queryCountInc("graph_repos_stars")
	query := `
    query ($owner_affiliation: [RepositoryAffiliation], $login: String!, $cursor: String) {
        user(login: $login) {
            repositories(first: 100, after: $cursor, ownerAffiliations: $owner_affiliation) {
                totalCount
                edges {
                    node {
                        ... on Repository {
                            nameWithOwner
                            stargazers {
                                totalCount
                            }
                        }
                    }
                }
                pageInfo {
                    endCursor
                    hasNextPage
                }
            }
        }
    }`
	parsed, _, _, err := graphql("graph_repos_stars", query, map[string]any{
		"owner_affiliation": ownerAffiliation,
		"login":             userName,
		"cursor":            cursor,
	})
	if err != nil {
		return 0, err
	}
	user := dataObj(parsed)["user"].(map[string]any)
	repos := user["repositories"].(map[string]any)
	switch countType {
	case "repos":
		return int(repos["totalCount"].(float64)), nil
	case "stars":
		return starsCounter(repos["edges"].([]any)), nil
	default:
		return 0, fmt.Errorf("graph_repos_stars unknown count type %q", countType)
	}
}

func starsCounter(edges []any) int {
	total := 0
	for _, edge := range edges {
		node := edge.(map[string]any)["node"].(map[string]any)
		stars := node["stargazers"].(map[string]any)
		total += int(stars["totalCount"].(float64))
	}
	return total
}

type locResult struct {
	add, del, commits int
	empty             bool
}

func recursiveLoc(owner, repoName string, data, cacheComment []string, additionTotal, deletionTotal, myCommits int, cursor any) (locResult, error) {
	queryCountInc("recursive_loc")
	query := `
    query ($repo_name: String!, $owner: String!, $cursor: String) {
        repository(name: $repo_name, owner: $owner) {
            defaultBranchRef {
                target {
                    ... on Commit {
                        history(first: 100, after: $cursor) {
                            totalCount
                            edges {
                                node {
                                    ... on Commit {
                                        committedDate
                                    }
                                    author {
                                        user {
                                            id
                                        }
                                    }
                                    deletions
                                    additions
                                }
                            }
                            pageInfo {
                                endCursor
                                hasNextPage
                            }
                        }
                    }
                }
            }
        }
    }`
	body, err := json.Marshal(map[string]any{"query": query, "variables": map[string]any{
		"repo_name": repoName,
		"owner":     owner,
		"cursor":    cursor,
	}})
	if err != nil {
		return locResult{}, err
	}
	req, err := http.NewRequest(http.MethodPost, "https://api.github.com/graphql", bytes.NewReader(body))
	if err != nil {
		return locResult{}, err
	}
	req.Header.Set("authorization", authHeader)
	req.Header.Set("content-type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return locResult{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return locResult{}, err
	}
	if resp.StatusCode == 200 {
		var parsed map[string]any
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return locResult{}, err
		}
		repo := dataObj(parsed)["repository"].(map[string]any)
		if repo["defaultBranchRef"] != nil {
			target := repo["defaultBranchRef"].(map[string]any)["target"].(map[string]any)
			history := target["history"].(map[string]any)
			return locCounterOneRepo(owner, repoName, data, cacheComment, history, additionTotal, deletionTotal, myCommits)
		}
		return locResult{empty: true}, nil
	}
	forceCloseFile(data, cacheComment)
	if resp.StatusCode == 403 {
		return locResult{}, fmt.Errorf("Too many requests in a short amount of time!\nYou've hit the non-documented anti-abuse limit!")
	}
	return locResult{}, fmt.Errorf("recursive_loc() has failed with a %d %s %v", resp.StatusCode, string(raw), queryCount)
}

func locCounterOneRepo(owner, repoName string, data, cacheComment []string, history map[string]any, additionTotal, deletionTotal, myCommits int) (locResult, error) {
	edges, _ := history["edges"].([]any)
	for _, edge := range edges {
		node := edge.(map[string]any)["node"].(map[string]any)
		if author, ok := node["author"].(map[string]any); ok {
			if user, ok := author["user"].(map[string]any); ok && user != nil {
				if id, _ := user["id"].(string); id == ownerID {
					myCommits++
					additionTotal += int(node["additions"].(float64))
					deletionTotal += int(node["deletions"].(float64))
				}
			}
		}
	}
	page := history["pageInfo"].(map[string]any)
	hasNext, _ := page["hasNextPage"].(bool)
	if len(edges) == 0 || !hasNext {
		return locResult{add: additionTotal, del: deletionTotal, commits: myCommits}, nil
	}
	return recursiveLoc(owner, repoName, data, cacheComment, additionTotal, deletionTotal, myCommits, page["endCursor"])
}

func locQuery(ownerAffiliation []string, commentSize int, forceCache bool, cursor any, edges []any) ([]any, error) {
	queryCountInc("loc_query")
	query := `
    query ($owner_affiliation: [RepositoryAffiliation], $login: String!, $cursor: String) {
        user(login: $login) {
            repositories(first: 60, after: $cursor, ownerAffiliations: $owner_affiliation) {
            edges {
                node {
                    ... on Repository {
                        nameWithOwner
                        defaultBranchRef {
                            target {
                                ... on Commit {
                                    history {
                                        totalCount
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
                pageInfo {
                    endCursor
                    hasNextPage
                }
            }
        }
    }`
	parsed, _, _, err := graphql("loc_query", query, map[string]any{
		"owner_affiliation": ownerAffiliation,
		"login":             userName,
		"cursor":            cursor,
	})
	if err != nil {
		return nil, err
	}
	user := dataObj(parsed)["user"].(map[string]any)
	repos := user["repositories"].(map[string]any)
	page := repos["pageInfo"].(map[string]any)
	pageEdges, _ := repos["edges"].([]any)
	edges = append(edges, pageEdges...)
	if hasNext, _ := page["hasNextPage"].(bool); hasNext {
		return locQuery(ownerAffiliation, commentSize, forceCache, page["endCursor"], edges)
	}
	return cacheBuilder(edges, commentSize, forceCache, 0, 0)
}

func cacheBuilder(edges []any, commentSize int, forceCache bool, locAdd, locDel int) ([]any, error) {
	cached := true
	filename := "cache/" + shaHex(userName) + ".txt"
	data, err := readLines(filename)
	if os.IsNotExist(err) {
		data = nil
		if commentSize > 0 {
			for i := 0; i < commentSize; i++ {
				data = append(data, "This line is a comment block. Write whatever you want here.\n")
			}
		}
		if err := writeLines(filename, data); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}

	if len(data)-commentSize != len(edges) || forceCache {
		cached = false
		if err := flushCache(edges, filename, commentSize); err != nil {
			return nil, err
		}
		data, err = readLines(filename)
		if err != nil {
			return nil, err
		}
	}

	cacheComment := append([]string(nil), data[:commentSize]...)
	data = data[commentSize:]
	for index := range edges {
		fields := strings.Fields(data[index])
		repoHash := fields[0]
		commitCount := fields[1]
		node := edges[index].(map[string]any)["node"].(map[string]any)
		nameWithOwner := node["nameWithOwner"].(string)
		if repoHash == shaHex(nameWithOwner) {
			total, ok := historyTotal(node)
			if !ok {
				data[index] = repoHash + " 0 0 0 0\n"
				continue
			}
			if atoi(commitCount) != total {
				parts := strings.Split(nameWithOwner, "/")
				owner, repoName := parts[0], parts[1]
				loc, err := recursiveLoc(owner, repoName, data, cacheComment, 0, 0, 0, nil)
				if err != nil {
					return nil, err
				}
				if loc.empty {
					data[index] = repoHash + " 0 0 0 0\n"
					continue
				}
				data[index] = fmt.Sprintf("%s %d %d %d %d\n", repoHash, total, loc.commits, loc.add, loc.del)
			}
		}
	}
	if err := writeLines(filename, append(cacheComment, data...)); err != nil {
		return nil, err
	}
	for _, line := range data {
		loc := strings.Fields(line)
		locAdd += atoi(loc[3])
		locDel += atoi(loc[4])
	}
	return []any{locAdd, locDel, locAdd - locDel, cached}, nil
}

func historyTotal(node map[string]any) (int, bool) {
	ref, ok := node["defaultBranchRef"].(map[string]any)
	if !ok || ref == nil {
		return 0, false
	}
	target, ok := ref["target"].(map[string]any)
	if !ok || target == nil {
		return 0, false
	}
	history, ok := target["history"].(map[string]any)
	if !ok || history == nil {
		return 0, false
	}
	total, ok := history["totalCount"].(float64)
	if !ok {
		return 0, false
	}
	return int(total), true
}

func flushCache(edges []any, filename string, commentSize int) error {
	data, err := readLines(filename)
	if err != nil {
		return err
	}
	var kept []string
	if commentSize > 0 {
		kept = data[:commentSize]
	}
	var b strings.Builder
	for _, line := range kept {
		b.WriteString(line)
	}
	for _, edge := range edges {
		node := edge.(map[string]any)["node"].(map[string]any)
		name := node["nameWithOwner"].(string)
		b.WriteString(shaHex(name) + " 0 0 0 0\n")
	}
	return os.WriteFile(filename, []byte(b.String()), 0o644)
}

func addArchive() ([]int, error) {
	data, err := readLines("cache/repository_archive.txt")
	if err != nil {
		return nil, err
	}
	old := data
	data = data[7 : len(data)-3]
	addedLoc, deletedLoc, addedCommits := 0, 0, 0
	contributedRepos := len(data)
	for _, line := range data {
		fields := strings.Fields(line)
		myCommits := fields[2]
		addedLoc += atoi(fields[3])
		deletedLoc += atoi(fields[4])
		if isDigit(myCommits) {
			addedCommits += atoi(myCommits)
		}
	}
	last := strings.Fields(old[len(old)-1])
	tail := last[4]
	addedCommits += atoi(tail[:len(tail)-1])
	return []int{addedLoc, deletedLoc, addedLoc - deletedLoc, addedCommits, contributedRepos}, nil
}

func forceCloseFile(data, cacheComment []string) {
	filename := "cache/" + shaHex(userName) + ".txt"
	_ = writeLines(filename, append(append([]string{}, cacheComment...), data...))
	fmt.Println("There was an error while writing to the cache file. The file,", filename, "has had the partial data saved and closed.")
}

func commitCounter(commentSize int) (int, error) {
	filename := "cache/" + shaHex(userName) + ".txt"
	data, err := readLines(filename)
	if err != nil {
		return 0, err
	}
	data = data[commentSize:]
	total := 0
	for _, line := range data {
		total += atoi(strings.Fields(line)[2])
	}
	return total, nil
}

func svgOverwrite(filename, ageData string, commitData, starData, repoData, contribData, followerData int, locData []string) error {
	_ = ageData // calculated and passed by the original script, never written into the SVG
	content, err := os.ReadFile(filename)
	if err != nil {
		return err
	}
	text := string(content)
	text = justifyFormat(text, "commit_data", commitData, 22)
	text = justifyFormat(text, "star_data", starData, 14)
	text = justifyFormat(text, "repo_data", repoData, 6)
	text = justifyFormat(text, "contrib_data", contribData, 0)
	text = justifyFormat(text, "follower_data", followerData, 10)
	text = justifyFormat(text, "loc_data", locData[2], 9)
	text = justifyFormat(text, "loc_add", locData[0], 0)
	text = justifyFormat(text, "loc_del", locData[1], 7)
	return os.WriteFile(filename, []byte(text), 0o644)
}

func justifyFormat(content, elementID string, newText any, length int) string {
	text := commaAny(newText)
	content = findAndReplace(content, elementID, text)
	justLen := length - utf8.RuneCountInString(text)
	if justLen < 0 {
		justLen = 0
	}
	var dots string
	switch justLen {
	case 0:
		dots = ""
	case 1:
		dots = " "
	case 2:
		dots = ". "
	default:
		dots = " " + strings.Repeat(".", justLen) + " "
	}
	return findAndReplace(content, elementID+"_dots", dots)
}

func findAndReplace(content, elementID, newText string) string {
	for _, quote := range []string{`"`, `'`} {
		needle := "id=" + quote + elementID + quote
		idx := strings.Index(content, needle)
		if idx < 0 {
			continue
		}
		start := strings.Index(content[idx:], ">")
		if start < 0 {
			return content
		}
		start = idx + start + 1
		end := strings.Index(content[start:], "<")
		if end < 0 {
			return content
		}
		end += start
		return content[:start] + newText + content[end:]
	}
	return content
}

func commaAny(v any) string {
	switch n := v.(type) {
	case int:
		return commaInt(n)
	case string:
		return n
	default:
		return fmt.Sprint(v)
	}
}

func commaInt(n int) string {
	sign := ""
	if n < 0 {
		sign = "-"
		n = -n
	}
	s := strconv.Itoa(n)
	var b strings.Builder
	b.WriteString(sign)
	lead := len(s) % 3
	if lead == 0 && len(s) > 0 {
		lead = 3
	}
	if len(s) > 0 {
		b.WriteString(s[:lead])
	}
	for i := lead; i < len(s); i += 3 {
		b.WriteByte(',')
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func shaHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func isDigit(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func readLines(filename string) ([]string, error) {
	raw, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, nil
	}
	text := string(raw)
	parts := strings.SplitAfter(text, "\n")
	if len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts, nil
}

func writeLines(filename string, lines []string) error {
	var b strings.Builder
	for _, line := range lines {
		b.WriteString(line)
	}
	return os.WriteFile(filename, []byte(b.String()), 0o644)
}
