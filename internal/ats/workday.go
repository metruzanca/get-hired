package ats

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/metruzanca/get-hired/internal/domain"
)

type workdayJobResponse struct {
	JobPostingInfo struct {
		Title               string   `json:"title"`
		JobDescription      string   `json:"jobDescription"`
		Location            string   `json:"location"`
		AdditionalLocations []string `json:"additionalLocations"`
		StartDate           string   `json:"startDate"`
		EndDate             string   `json:"endDate"`
		TimeType            string   `json:"timeType"`
		JobReqID            string   `json:"jobReqId"`
		ExternalURL         string   `json:"externalUrl"`
		Country             struct {
			Descriptor string `json:"descriptor"`
			ID         string `json:"id"`
		} `json:"country"`
		RemoteType               *string `json:"remoteType"`
		CanApply                 bool    `json:"canApply"`
		QuestionnaireID          string  `json:"questionnaireId"`
		SecondaryQuestionnaireID string  `json:"secondaryQuestionnaireId"`
	} `json:"jobPostingInfo"`
}

func (c *Checker) checkWorkday(ctx context.Context, ref Ref) (domain.ATSPosting, error) {
	base := postingBase(ref)
	endpoint := fmt.Sprintf("https://%s/wday/cxs/%s/%s%s",
		ref.Host, ref.Tenant, ref.Board, ref.ExternalPath)
	body, status, err := c.fetcher.Get(ctx, endpoint)
	if err != nil {
		return base, err
	}
	if status == http.StatusNotFound || status == http.StatusGone {
		base.Status = domain.ATSClosed
		return base, nil
	}
	if status != http.StatusOK {
		return base, fmt.Errorf("workday job %s returned status %d", endpoint, status)
	}
	var parsed workdayJobResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return base, fmt.Errorf("decode workday job %s: %w", endpoint, err)
	}
	info := parsed.JobPostingInfo
	if strings.TrimSpace(info.Title) == "" {
		return base, fmt.Errorf("workday job %s did not contain a title", endpoint)
	}
	page := strings.TrimSpace(info.ExternalURL)
	if page == "" {
		page = ref.URL
	}
	apply := strings.TrimSuffix(page, "/")
	if !strings.HasSuffix(apply, "/apply") {
		apply += "/apply"
	}
	location := strings.TrimSpace(info.Location)
	if len(info.AdditionalLocations) > 0 {
		location = strings.Join(nonEmpty(append([]string{location}, info.AdditionalLocations...)...), "; ")
	}
	remoteType := ""
	if info.RemoteType != nil {
		remoteType = *info.RemoteType
	}
	workplace := normalizeWorkplace(remoteType)
	if workplace == "" {
		workplace = workplaceFromText(location)
	}
	details, _ := json.Marshal(map[string]any{
		"startDate":                info.StartDate,
		"endDate":                  info.EndDate,
		"timeType":                 info.TimeType,
		"jobReqId":                 info.JobReqID,
		"country":                  info.Country.Descriptor,
		"remoteType":               remoteType,
		"canApply":                 info.CanApply,
		"questionnaireId":          info.QuestionnaireID,
		"secondaryQuestionnaireId": info.SecondaryQuestionnaireID,
	})
	linkStatus := domain.ATSOpen
	if deadlinePassed(info.EndDate) {
		linkStatus = domain.ATSClosed
	}
	return domain.ATSPosting{
		Provider:    domain.ATSWorkday,
		JobID:       firstNonEmpty(strings.TrimSpace(info.JobReqID), ref.JobID),
		URL:         page,
		ApplyURL:    apply,
		Status:      linkStatus,
		Title:       strings.TrimSpace(info.Title),
		Location:    location,
		Workplace:   workplace,
		Description: htmlToText(info.JobDescription),
		DetailsJSON: string(details),
	}, nil
}
