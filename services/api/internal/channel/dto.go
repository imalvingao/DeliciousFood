package channel

import (
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
)

func mapAccountStatusToDTO(status string) httpapi.ChannelAccountStatus {
	switch status {
	case AccountStatusActive:
		return httpapi.ChannelAccountStatusActive
	case AccountStatusRevoked:
		return httpapi.ChannelAccountStatusRevoked
	case AccountStatusExpired:
		return httpapi.ChannelAccountStatusExpired
	default:
		return httpapi.ChannelAccountStatusPendingAuth
	}
}

func mapAuthStatusToDTO(status string) *httpapi.ChannelAccountAuthStatus {
	var v httpapi.ChannelAccountAuthStatus
	switch status {
	case AuthStatusAuthorized:
		v = httpapi.ChannelAccountAuthStatusAuthorized
	case AuthStatusRevoked:
		v = httpapi.ChannelAccountAuthStatusRevoked
	case AuthStatusPending:
		v = httpapi.ChannelAccountAuthStatusPending
	case AuthStatusExpired:
		v = httpapi.ChannelAccountAuthStatusExpired
	default:
		v = httpapi.ChannelAccountAuthStatusUnauthorized
	}
	return &v
}

func toChannelAccountDTO(row *ChannelAccountRow) httpapi.ChannelAccount {
	if row == nil {
		return httpapi.ChannelAccount{}
	}
	dto := httpapi.ChannelAccount{
		Id:           row.ID,
		ChannelCode:  row.ChannelCode,
		OwnerType:    httpapi.ChannelAccountOwnerType(AccountAPIOwnerType(row)),
		OwnerId:      row.OwnerID,
		DisplayName:  strPtrCopy(&row.DisplayName),
		Status:       mapAccountStatusToDTO(row.Status),
		AuthStatus:   mapAuthStatusToDTO(row.AuthStatus),
		AuthorizedAt: timePtrIf(row.AuthorizedAt),
		RevokedAt:    timePtrIf(row.RevokedAt),
		CreatedAt:    timePtr(row.CreatedAt),
		UpdatedAt:    timePtr(row.UpdatedAt),
	}
	if row.ExternalID != "" {
		ext := row.ExternalID
		dto.ExternalAccountId = &ext
	}
	return dto
}

func channelAccountDTOList(rows []ChannelAccountRow) []httpapi.ChannelAccount {
	out := make([]httpapi.ChannelAccount, 0, len(rows))
	for i := range rows {
		out = append(out, toChannelAccountDTO(&rows[i]))
	}
	return out
}

func mapLicenseStatusToDTO(status string) httpapi.ContentLicenseStatus {
	switch status {
	case LicenseStatusRevoked:
		return httpapi.ContentLicenseStatusRevoked
	case LicenseStatusExpired:
		return httpapi.ContentLicenseStatusExpired
	default:
		return httpapi.ContentLicenseStatusActive
	}
}

func toContentLicenseDTO(row *ContentLicenseRow) httpapi.ContentLicense {
	if row == nil {
		return httpapi.ContentLicense{}
	}
	scope := licensePrimaryScope(row.AllowedScopeJSON)
	if scope == "" {
		scope = LicenseScopeInternal
	}
	dto := httpapi.ContentLicense{
		Id:           row.ID,
		ContentId:    row.ContentID,
		LicenseeType: httpapi.ContentLicenseLicenseeType(row.LicenseeType),
		LicenseeId:   row.LicenseeID,
		Scope:        httpapi.ContentLicenseScope(scope),
		Status:       mapLicenseStatusToDTO(row.Status),
		ExpiresAt:    timePtrIf(row.ExpiresAt),
		CreatedAt:    timePtr(row.CreatedAt),
		UpdatedAt:    timePtr(row.UpdatedAt),
	}
	if row.LicensorType == LicensorTypeMerchant && row.LicensorID != "" {
		licensor := row.LicensorID
		dto.LicensorMerchantId = &licensor
	}
	return dto
}

func contentLicenseDTOList(rows []ContentLicenseRow) []httpapi.ContentLicense {
	out := make([]httpapi.ContentLicense, 0, len(rows))
	for i := range rows {
		out = append(out, toContentLicenseDTO(&rows[i]))
	}
	return out
}

func mapTaskStatusToDTO(status string) httpapi.DistributionTaskStatus {
	return httpapi.DistributionTaskStatus(status)
}

func toTaskDTO(row *DistributionTaskRow) httpapi.DistributionTask {
	if row == nil {
		return httpapi.DistributionTask{}
	}
	media := parseStringArray(row.MediaIDsJSON)
	title := row.Title
	retry := row.RetryCount
	dto := httpapi.DistributionTask{
		Id:               row.ID,
		ContentId:        row.ContentID,
		ChannelAccountId: row.AccountID,
		Status:           mapTaskStatusToDTO(row.Status),
		MediaUrls:        &media,
		Title:            &title,
		Body:             strPtrCopy(row.Body),
		PublishRef:       strPtrCopy(row.PublishRef),
		PublishUrl:       strPtrCopy(row.PublishURL),
		SubmittedBy:      strPtrCopy(row.SubmittedBy),
		ReviewedBy:       strPtrCopy(row.ApprovedBy),
		ReviewedAt:       timePtrIf(row.ApprovedAt),
		RejectReason:     strPtrCopy(row.RejectReason),
		PublishedAt:      timePtrIf(row.PublishedAt),
		ErrorMessage:     strPtrCopy(row.ErrorMessage),
		RetryCount:       &retry,
		ScheduledAt:      timePtrIf(row.ScheduledAt),
		CreatedAt:        timePtr(row.CreatedAt),
		UpdatedAt:        timePtr(row.UpdatedAt),
	}
	licenseID := row.LicenseID
	dto.ContentLicenseId = &licenseID
	channelCode := row.ChannelCode
	dto.ChannelCode = &channelCode
	approval := httpapi.DistributionTaskApprovalStatus(row.ApprovalStatus)
	dto.ApprovalStatus = &approval
	if attr := parseJSONMap(row.AttributionJSON); attr != nil {
		dto.Attribution = &attr
	}
	if res := parseJSONMap(row.ResultJSON); res != nil {
		dto.PublishResult = &res
	}
	return dto
}

func taskDTOList(rows []DistributionTaskRow) []httpapi.DistributionTask {
	out := make([]httpapi.DistributionTask, 0, len(rows))
	for i := range rows {
		out = append(out, toTaskDTO(&rows[i]))
	}
	return out
}

func toAttributionDTO(data *AttributionData) httpapi.DistributionAttribution {
	if data == nil || data.Task == nil {
		return httpapi.DistributionAttribution{}
	}
	views := data.Stats.Views
	clicks := data.Stats.Clicks
	bookings := data.Stats.Bookings
	gmv := 0
	available := data.Available
	updatedAt := data.UpdatedAt
	dto := httpapi.DistributionAttribution{
		TaskId:     data.Task.ID,
		PublishUrl: strPtrCopy(data.PublishURL),
		Views:      &views,
		Clicks:     &clicks,
		Bookings:   &bookings,
		GmvFen:     &gmv,
		UpdatedAt:  timePtr(updatedAt),
		Available:  &available,
	}
	if data.Note != "" {
		note := data.Note
		dto.Note = &note
	}
	return dto
}

func mapReviewStatusToDTO(status string) httpapi.ReviewStatus {
	switch status {
	case "approved":
		return httpapi.ReviewStatusApproved
	case "rejected", "hidden":
		return httpapi.ReviewStatusRejected
	default:
		return httpapi.ReviewStatusPending
	}
}

func toContentPostDTO(row *ContentRow) httpapi.ContentPost {
	if row == nil {
		return httpapi.ContentPost{}
	}
	media := parseStringArray(row.MediaIDsJSON)
	tags := parseStringArray(row.TagsJSON)
	likes := row.LikeCount
	shares := 0
	views := 0
	dto := httpapi.ContentPost{
		Id:           row.ID,
		MerchantId:   row.MerchantID,
		AuthorUserId: row.AuthorID,
		Type:         httpapi.ContentPostType(row.Type),
		Title:        row.Title,
		Body:         strPtrCopy(row.Body),
		ReviewStatus: mapReviewStatusToDTO(row.ReviewStatus),
		MediaUrls:    &media,
		Tags:         &tags,
		PublishedAt:  timePtrIf(row.PublishedAt),
		CreatedAt:    timePtr(row.CreatedAt),
		UpdatedAt:    timePtr(row.UpdatedAt),
		Stats: &struct {
			Likes  *int `json:"likes,omitempty"`
			Shares *int `json:"shares,omitempty"`
			Views  *int `json:"views,omitempty"`
		}{Likes: &likes, Shares: &shares, Views: &views},
	}
	return dto
}

func contentPostDTOList(rows []ContentRow) []httpapi.ContentPost {
	out := make([]httpapi.ContentPost, 0, len(rows))
	for i := range rows {
		out = append(out, toContentPostDTO(&rows[i]))
	}
	return out
}

var _ = time.Time{}
