package main

// the scraper seems to not have acquired every station from the radio.garden apis. possible reasons why:
// 1) searching for a place on the search api only returns 20 hits (stations) max
// 1a) there are 11180 placesm so if we do search for each surely that give complete coverage?
// 1B) BUT some capital cities like Paris/Moscow will have more than 20 stations o
// to get the code below, search for the place name then get the/all hits that have the type: place, then from that object take the map field or url last segment when delimited by /
// note: some searches of places will return lists from multiple countries eg boston gb and boston usa
// so check country codes, code field and make sure when we are iterating over places, that the country matches too (subtitle field)
// https://radio.garden/api/ara/content/page/MQfEnBji/channels?s=1&hl=en this has every station from a place eg moscow - has its own place id

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gocolly/colly/v2"
	"github.com/schollz/progressbar/v3"
	"gorm.io/gorm"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
)

var debug = true

func getStreamLinksForPlace(place string, db *gorm.DB) {
	var streamLinks []string

	c := colly.NewCollector(colly.Async(true))
	c.SetRedirectHandler(
		func(req *http.Request, via []*http.Request) error {
			streamLinks = append(streamLinks, req.URL.String())

			return http.ErrUseLastResponse
		})

	c.Visit(fmt.Sprintf("https://radio.garden/api/ara/content/listen/%s/channel.mp3", place))
	c.Wait()
}

func getStreamLink(stationData StationData, db *gorm.DB) {
	var redirectURL string

	c := colly.NewCollector(colly.Async(true))

	c.OnRequest(func(r *colly.Request) {
	})

	c.OnResponse(func(res *colly.Response) {
	})

	c.SetRedirectHandler(
		func(req *http.Request, via []*http.Request) error {
			redirectURL = req.URL.String()
			stationData.StreamLink = redirectURL
			station := Station{Name: stationData.Title, Country: stationData.Country, Place: stationData.Place, StationCode: stationData.SearchID, StreamURL: redirectURL}
			ctx := context.Background()
			err := gorm.G[Station](db).Create(ctx, &station)
			fmt.Println("inserting")

			if err != nil {
				fmt.Println("Error inserting station into database:", err)
			}
			fmt.Printf("✓ Inserted: %s - %s\n", stationData.Title, redirectURL)

			return http.ErrUseLastResponse
		})

	c.Visit(fmt.Sprintf("https://radio.garden/api/ara/content/listen/%s/channel.mp3", stationData.SearchID))
	c.Wait()

}

func getStreamLinks(db *gorm.DB) {

	var redirectURL string
	bar := progressbar.Default(int64(len(stationList)))
	c := colly.NewCollector()
	var wg sync.WaitGroup

	c.OnRequest(func(r *colly.Request) {
		// fmt.Println("Visiting stream link request URL:", r.URL.String())
	})

	c.OnResponse(func(res *colly.Response) {
		// fmt.Println("Inside processStreamLink", res.Request.URL)
	})

	// ctx := colly.NewContext()
	for i, stationData := range stationList {
		if debug && i >= 2 {
			return
		}
		wg.Add(1)
		c.SetRedirectHandler(
			func(req *http.Request, via []*http.Request) error {
				redirectURL = req.URL.String()
				stationList[i].StreamLink = redirectURL
				station := Station{Name: stationList[i].Title, Country: stationList[i].Country, Place: stationList[i].Place, StationCode: stationList[i].SearchID, StreamURL: redirectURL}
				ctx := context.Background()
				err := gorm.G[Station](db).Create(ctx, &station)

				if err != nil {
					fmt.Println("Error inserting station into database:", err)
				}

				// fmt.Println("Redirected to:", req.URL.String())
				wg.Done()
				return http.ErrUseLastResponse
			})

		c.Visit(fmt.Sprintf("https://radio.garden/api/ara/content/listen/%s/channel.mp3", stationData.SearchID))

		hitLogger.Printf("Updating stationList  with stream link: %s\n", redirectURL)
		bar.Add(1)
	}

	wg.Wait()
	// hitLogger.Println(stationList[0].StreamLink)
}

func (station *StationData) UpdateStreamLink(redirectURL string) {
	station.StreamLink = redirectURL
}

func searchPlaces(ch chan StationData) {
	defer close(ch)

	c := colly.NewCollector()
	//register new response handler for searching each place, this one acquires the station ids we need for the api call that gets the stream link
	c.OnResponse(func(res *colly.Response) {
		err := json.Unmarshal(res.Body, &hitsData)
		if err != nil {
			hitLogger.Println("Error unmarshalling JSON:", err)
		}

		// hitLogger.Println("Processing search hits for URL:", res.Request.URL.String())
		// hitLogger.Printf("Total hits found: %d\n", len(hitsData.Hits.Hits))

		for _, hit := range hitsData.Hits.Hits {
			if hit.Source.Type != "channel" {
				continue
			}
			splitURL := strings.Split(hit.Source.Page.Url, "/")
			searchID := splitURL[len(splitURL)-1]

			newStation := StationData{
				SearchID: searchID,
				Place:    hit.Source.Page.Place.Title,
				Country:  hit.Source.Page.Country.Title,
				Title:    hit.Source.Page.Title,
			}

			stationList = append(stationList, newStation)
			ch <- newStation

			hitLogger.Printf("Found Station - Country: %s, Place: %s, Title: %s, SearchID: %s\n", newStation.Country, newStation.Place, newStation.Title, newStation.SearchID)
		}
	})

	hitLogger = log.New(os.Stdout, "hit:", log.LstdFlags)

	fmt.Println("Starting searches of places:")
	bar := progressbar.Default(int64(len(placesData.Data.List)))

	for i, place := range placesData.Data.List {
		if debug && i >= 1 {
			return
		}
		url := fmt.Sprintf("https://radio.garden/api/search?s=1&hl=en&q=%s", place.Title)
		fmt.Println(url)
		c.Visit(url)
		bar.Add(1)
	}
	c.Wait()
	fmt.Println("Completed searches of places.")

	file, err := os.Create("stations.json")
	if err != nil {
		panic(err)
	}
	defer file.Close()

	encoder := json.NewEncoder(file)
	if err := encoder.Encode(stationList); err != nil {
		panic(err)
	}
	fmt.Println("Processed search hits and updated stations.json")
}

/* check if we already have a json list of places on disk, otherwise visit the place details endpoint to get the list of places
* we then want the place ids
 */
func preparePlaces() {
	c := colly.NewCollector()
	if _, err := os.Stat("places.json"); err == nil {
		fmt.Println("places.json exists, loading from file...")
		content, err := os.ReadFile("./places.json")
		if err != nil {
			log.Fatal("Error when opening file: ", err)
		}

		err = json.Unmarshal(content, &placesData)
		if err != nil {
			log.Fatal("Error during Unmarshal(): ", err)
		}

	} else if errors.Is(err, os.ErrNotExist) {
		fmt.Println("places.json does not exist, fetching places data...")
		// first get the list of places from https://radio.garden/api/ara/content/places-details?s=1&hl=en
		hasVisited, err := c.HasVisited("https://radio.garden/api/ara/content/places-details?s=1&hl=en")
		if err != nil {
			fmt.Println("Error checking visited URL:", err)
			return
		}
		if !hasVisited {
			c.OnResponse(func(res *colly.Response) {
				err := json.Unmarshal(res.Body, &placesData)
				if err != nil {
					fmt.Println("Error unmarshalling JSON:", err)
				}
				res.Save("places.json")
				//TODO: store top level version id and then the key value pairs of the list, cron to compare apiversions and rerun scraper
			})
			c.Visit("https://radio.garden/api/ara/content/places-details?s=1&hl=en")
		}
	}
}

type SearchPlaceHits struct {
	Version    string `json:"version"`
	ApiVersion int    `json:"apiVersion"`
	Took       int    `json:"took"`
	Query      string `json:"query"`
	Hits       struct {
		Hits []SearchPlaceHit `json:"hits"`
	} `json:"hits"`
}

type SearchPlaceHit struct {
	Source struct {
		MapCode string `json:"code"`
		Page    struct {
			MapCode       string `json:"map"`
			Url           string `json:"url"`
			PageOrChannel string `json:"type"`
			Count         int    `json:"count"`
			Title         string `json:"title"`
			Place         string `json:"subtitle"`
		} `json:"page"`
		PlaceOrChannel string `json:"type"`
	} `json:"_source"`
	Score float64 `json:"_score"`
}

func getPlaceCodes() {
	fmt.Println("Starting getPlaceCodes", len(placesData.Data.List))
	c := colly.NewCollector()
	var index *int
	indexVal := 0
	index = &indexVal

	var wg sync.WaitGroup

	c.OnResponse(func(res *colly.Response) {
		fmt.Println("Inside getPlaceCodes response handler", res.Request.URL)
		// var un SearchPlaceHits
		var searchPlaceHits SearchPlaceHits
		err := json.Unmarshal(res.Body, &searchPlaceHits)
		// err := json.Unmarshal(res.Body, &un)
		// fmt.Println("Unmarshalled searchPlaceHits:", (searchPlaceHits.hits.Hits))
		if err != nil {
			fmt.Println("Error unmarshalling JSON:", err)
		}
		fmt.Println("about toProcessing hit for place:", searchPlaceHits.Hits.Hits)
		for _, place := range searchPlaceHits.Hits.Hits {
			fmt.Println("Processing hit for place:", place.Source.Page.Title, place.Source.PlaceOrChannel)
			if place.Source.PlaceOrChannel == "map" {
				fmt.Println("Found map code for place:", place.Source.Page.Title, place.Source.Page.MapCode)
				placesData.Data.List[*index].MapCode = place.Source.Page.MapCode
				break
			}
		}
		wg.Done()
	})

	for i, place := range placesData.Data.List {
		url := fmt.Sprintf("https://radio.garden/api/search?s=1&hl=en&q=%s", place.Title)
		*index = i
		wg.Add(1)
		c.Visit(url)
		if *index >= 2 && debug {
			return
		}
	}
	wg.Wait()
	fmt.Println("Completed getPlaceCodes.")

	file, err := os.Create("placesWithMapCodes.json")
	if err != nil {
		panic(err)
	}
	defer file.Close()

	encoder := json.NewEncoder(file)
	if err := encoder.Encode(placesData); err != nil {
		panic(err)
	}
	fmt.Println("Processed search hits and updated places.json")

}

type PlacesBody struct {
	ApiVersion int    `json:"apiVersion"`
	Version    string `json:"version"`
	Data       struct {
		Version string `json:"version"`
		List    []struct {
			Country string `json:"country"`
			Title   string `json:"title"`
			MapCode string `json:"mapCode,omitempty"`
		}
	}
}

type StationInfo struct {
	// code: "country code ie UK"
	Code string `json:"code"`
	// type: "channel or place"
	Type string `json:"type"`
	Page struct {
		// url: "/listen/wesite/id",
		Url   string `json:"url"`
		Type  string `json:"type"`
		Place struct {
			Title string `json:"title"`
		}
		// subtitle: "place, country"
		Subtitle string `json:"subtitle"`
		Country  struct {
			Title string `json:"title"`
		}
		//title: "radio station name"
		Title string `json:"title"`
	}
}

type SearchBodyChannel struct {
	Took  int    `json:"took"`
	Query string `json:"query"`
	Hits  struct {
		Hits []struct {
			Source StationInfo `json:"_source"`
		}
	}
}

var placesData PlacesBody
var hitsData SearchBodyChannel

/*
	 {
	    "apiVersion": 0,
	    "version": "ab94726",
	    "data": {
	        "version": "ab94726",
	        "list": [
	            {
	                "country": "France",
	                "title": "Paris"
	            },
	            {
	                "country": "Portugal",
	                "title": "Funchal"
	            },
							...
						]
				}
			}
*/

type StationData struct {
	Place      string `json:"place"`
	SearchID   string `json:"searchID"`
	Country    string `json:"country"`
	Title      string `json:"title"`
	StreamLink string `json:"streamLink,omitempty"`
}

// type StationList []StationData
// type StationList struct {
// 	Stations []StationData `json:"stations"`
// }

var stationList []StationData

var hitLogger *log.Logger
