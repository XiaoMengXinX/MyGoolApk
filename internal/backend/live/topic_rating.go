package live

import (
	"context"
	"strconv"

	"app/internal/backend"
	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
)

func (b *coolapkBackend) TopicRatingTrends(ctx context.Context, scope backend.RatingScope) (backend.RatingTrends, error) {
	var r *coolapk.RawResponse
	var err error
	if scope.Product {
		r, err = b.client.GetProductRatingChartWithCtx(ctx, scope.ID)
	} else {
		r, err = b.client.GetTopicRatingChartWithCtx(ctx, scope.ID)
	}
	if err != nil {
		return backend.RatingTrends{}, err
	}
	o, err := decodeAPIObject(r.Data)
	if err != nil {
		return backend.RatingTrends{}, err
	}
	key := ratingChartKey(scope.Owners)
	return backend.RatingTrends{
		Day:   ratingTrend(apiObject(apiObject(o, "day"), key)),
		Week:  ratingTrend(apiObject(apiObject(o, "week"), key)),
		Month: ratingTrend(apiObject(apiObject(o, "month"), key)),
	}, nil
}

// ratingChartKey names the chart of the owners' ratings or of everyone's;
// a product's chart holds both, a topic's only everyone's.
func ratingChartKey(owners bool) string {
	if owners {
		return "ownerRatingChart"
	}
	return "ratingChart"
}

func ratingTrend(chart map[string]any) backend.RatingTrend {
	t := backend.RatingTrend{ScoreCeiling: 10}
	if axes := apiObjects(chart, "y"); len(axes) == 2 {
		floor, _ := strconv.ParseFloat(firstAPIString(axes[0], "min"), 32)
		ceil, _ := strconv.ParseFloat(firstAPIString(axes[0], "max"), 32)
		if floor >= 0 && floor < ceil && ceil <= 10 {
			t.ScoreFloor, t.ScoreCeiling = float32(floor), float32(ceil)
		}
		t.CountCeiling = apiInt(axes[1], "max")
	}
	for _, o := range apiObjects(chart, "x") {
		date := firstAPIString(o, "datelineStr")
		if date == "" {
			continue
		}
		score, _ := strconv.ParseFloat(searchScore(o, "score"), 32)
		count := apiInt(o, "count")
		t.CountCeiling = max(t.CountCeiling, count)
		t.Periods = append(t.Periods, backend.RatingPeriod{Date: date, Score: float32(score), Count: count})
	}
	return t
}

func (b *coolapkBackend) TopicNodeRatings(ctx context.Context, q backend.NodeRatingQuery) (backend.NodeRatingPage, error) {
	list := coolapk.ListRequest{Page: q.Page, FirstItem: q.Cursor.FirstItem, LastItem: q.Cursor.LastItem}
	filter := coolapk.RatingFilter{Star: q.Filter.Star}
	switch q.Filter.Detail {
	case backend.RatingDetailOnly:
		filter.Detailed = new(true)
	case backend.RatingDetailOff:
		filter.Detailed = new(false)
	}
	switch q.Filter.Comment {
	case backend.RatingCommentAll:
		filter.Comment = new(coolapk.RatingCommentAll)
	case backend.RatingWithComment:
		filter.Comment = new(coolapk.RatingWithComment)
	case backend.RatingWithoutComment:
		filter.Comment = new(coolapk.RatingWithoutComment)
	}
	var response *coolapk.RawResponse
	var err error
	if q.Scope.Product {
		response, err = b.client.GetProductRatingsWithCtx(ctx, coolapk.ProductRatingsRequest{
			ListRequest: list, RatingFilter: filter, ProductID: q.Scope.ID, Owner: q.Scope.Owners,
		})
	} else {
		response, err = b.client.GetTopicRatingsWithCtx(ctx, coolapk.TopicRatingsRequest{
			ListRequest: list, TopicID: q.Scope.ID, Star: filter.Star, Detailed: filter.Detailed, Comment: filter.Comment,
		})
	}
	objects, err := listObjects(response, err)
	if err != nil {
		return backend.NodeRatingPage{}, err
	}
	return nodeRatingPage(objects, q.Cursor, q.Page), nil
}

func nodeRatingPage(objects []map[string]any, cursor backend.ListCursor, page int) backend.NodeRatingPage {
	var items []backend.NodeRating
	for _, o := range objects {
		if firstAPIString(o, "entityType") != "nodeRating" {
			continue
		}
		id := firstAPIString(o, "entityId")
		if id == "" {
			continue
		}
		feed := firstAPIString(o, "feed_id")
		if feed == "0" {
			feed = ""
		}
		items = append(items, backend.NodeRating{ID: id, FeedID: feed, Stars: apiInt(o, "star"),
			Author: authorFromObject(o), Detailed: apiInt(o, "v4_has_rating_score") == 1, Owner: apiInt(o, "is_owner") == 1})
	}
	if page == 1 {
		cursor = backend.ListCursor{}
	}
	if len(items) > 0 {
		if cursor.FirstItem == "" {
			cursor.FirstItem = items[0].ID
		}
		cursor.LastItem = items[len(items)-1].ID
	}
	return backend.NodeRatingPage{Items: items, HasMore: len(items) > 0, Cursor: cursor}
}
