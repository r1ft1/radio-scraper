package main

import (
	"context"
	// "gorm.io/driver/sqlite"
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

// the response should have status 302 found. the browser will redirect this but we just want the link

var debug = false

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
			c.OnResponse(processPlaces)
			c.Visit("https://radio.garden/api/ara/content/places-details?s=1&hl=en")
		}
	}
}

type PlacesBody struct {
	ApiVersion int    `json:"apiVersion"`
	Version    string `json:"version"`
	Data       struct {
		Version string `json:"version"`
		List    []struct {
			Country string `json:"country"`
			Title   string `json:"title"`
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
func processPlaces(res *colly.Response) {
	err := json.Unmarshal(res.Body, &placesData)
	if err != nil {
		fmt.Println("Error unmarshalling JSON:", err)
	}
	res.Save("places.json")
	//TODO: store top level version id and then the key value pairs of the list, cron to compare apiversions and rerun scraper
}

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
