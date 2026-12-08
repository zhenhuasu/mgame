package repo

import (
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func bsonMongoFindLimit(limit int) *options.FindOptionsBuilder {
	return options.Find().SetLimit(int64(limit))
}
