package main

import (
	// "context"
	"fmt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type Station struct {
	gorm.Model
	Name        string
	Country     string
	Place       string
	StreamURL   string
	StationCode string `gorm:"unique"`
}

func main() {

	db, err := gorm.Open(sqlite.Open("test.db"), &gorm.Config{})
	if err != nil {
		panic("failed to connect database")
	}
	fmt.Println("Database connection established.")

	// ctx := context.Background()

	// Migrate the schema
	db.AutoMigrate(&Station{})

	// preparePlaces()
	// getPlaceCodes()
	// getStationsFromMapCode()
	//
	// ch := make(chan StationData, 100)
	//
	// go searchPlaces(ch)
	//
	// for i := range ch {
	// getStreamLink(i, db)
	// }
	getStreamLinks(db)
	fmt.Println("All stations processed!")
}
