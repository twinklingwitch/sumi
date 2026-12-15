// Package api implements a typed client for the WaniKani API v2.
//
// Reference: https://docs.api.wanikani.com/20170710/
package api

import (
	"encoding/json"
	"time"
)

// Revision is the API revision this client is written against.
const Revision = "20170710"

// DefaultBaseURL is the production API endpoint.
const DefaultBaseURL = "https://api.wanikani.com/v2"

// Subject object kinds.
const (
	ObjectRadical        = "radical"
	ObjectKanji          = "kanji"
	ObjectVocabulary     = "vocabulary"
	ObjectKanaVocabulary = "kana_vocabulary"
)

// Collection is the envelope for paginated list responses.
type Collection[T any] struct {
	Object        string        `json:"object"`
	URL           string        `json:"url"`
	Pages         Pages         `json:"pages"`
	TotalCount    int           `json:"total_count"`
	DataUpdatedAt *time.Time    `json:"data_updated_at"`
	Data          []Resource[T] `json:"data"`
}

// Pages holds pagination cursors.
type Pages struct {
	PerPage     int    `json:"per_page"`
	NextURL     string `json:"next_url"`
	PreviousURL string `json:"previous_url"`
}

// Resource is the envelope for a single API resource.
type Resource[T any] struct {
	ID            int       `json:"id"`
	Object        string    `json:"object"`
	URL           string    `json:"url"`
	DataUpdatedAt time.Time `json:"data_updated_at"`
	Data          T         `json:"data"`
}

// User is the authenticated account.
type User struct {
	ID                       string          `json:"id"`
	Username                 string          `json:"username"`
	Level                    int             `json:"level"`
	ProfileURL               string          `json:"profile_url"`
	StartedAt                time.Time       `json:"started_at"`
	CurrentVacationStartedAt *time.Time      `json:"current_vacation_started_at"`
	Subscription             Subscription    `json:"subscription"`
	Preferences              UserPreferences `json:"preferences"`
}

// Subscription describes the account's plan.
type Subscription struct {
	Active          bool       `json:"active"`
	Type            string     `json:"type"`
	MaxLevelGranted int        `json:"max_level_granted"`
	PeriodEndsAt    *time.Time `json:"period_ends_at"`
}

// UserPreferences mirrors the settings configured on wanikani.com.
type UserPreferences struct {
	DefaultVoiceActorID        int    `json:"default_voice_actor_id"`
	ExtraStudyAutoplayAudio    bool   `json:"extra_study_autoplay_audio"`
	LessonsAutoplayAudio       bool   `json:"lessons_autoplay_audio"`
	LessonsBatchSize           int    `json:"lessons_batch_size"`
	LessonsPresentationOrder   string `json:"lessons_presentation_order"`
	ReviewsAutoplayAudio       bool   `json:"reviews_autoplay_audio"`
	ReviewsDisplaySRSIndicator bool   `json:"reviews_display_srs_indicator"`
	ReviewsPresentationOrder   string `json:"reviews_presentation_order"`
}

// Meaning is an English meaning of a subject.
type Meaning struct {
	Meaning        string `json:"meaning"`
	Primary        bool   `json:"primary"`
	AcceptedAnswer bool   `json:"accepted_answer"`
}

// AuxiliaryMeaning is an extra whitelisted or blacklisted answer.
type AuxiliaryMeaning struct {
	Meaning string `json:"meaning"`
	Type    string `json:"type"` // "whitelist" | "blacklist"
}

// Reading is a Japanese reading of a kanji or vocabulary subject.
type Reading struct {
	Reading        string `json:"reading"`
	Primary        bool   `json:"primary"`
	AcceptedAnswer bool   `json:"accepted_answer"`
	Type           string `json:"type,omitempty"` // kanji only: onyomi | kunyomi | nanori
}

// CharacterImage is an image rendition of a radical without a Unicode glyph.
type CharacterImage struct {
	URL         string          `json:"url"`
	ContentType string          `json:"content_type"`
	Metadata    json.RawMessage `json:"metadata"`
}

// ContextSentence is an example sentence for vocabulary.
type ContextSentence struct {
	EN string `json:"en"`
	JA string `json:"ja"`
}

// PronunciationAudio is a recorded pronunciation of a vocabulary item.
type PronunciationAudio struct {
	URL         string            `json:"url"`
	ContentType string            `json:"content_type"`
	Metadata    PronunciationMeta `json:"metadata"`
}

// PronunciationMeta describes the speaker of a recording.
type PronunciationMeta struct {
	Gender           string `json:"gender"`
	SourceID         int    `json:"source_id"`
	Pronunciation    string `json:"pronunciation"`
	VoiceActorID     int    `json:"voice_actor_id"`
	VoiceActorName   string `json:"voice_actor_name"`
	VoiceDescription string `json:"voice_description"`
}

// Subject is the union of radical, kanji, vocabulary and kana vocabulary
// payloads. Fields that do not apply to a given kind are left empty.
type Subject struct {
	AuxiliaryMeanings        []AuxiliaryMeaning   `json:"auxiliary_meanings"`
	Characters               *string              `json:"characters"`
	CreatedAt                time.Time            `json:"created_at"`
	DocumentURL              string               `json:"document_url"`
	HiddenAt                 *time.Time           `json:"hidden_at"`
	LessonPosition           int                  `json:"lesson_position"`
	Level                    int                  `json:"level"`
	MeaningMnemonic          string               `json:"meaning_mnemonic"`
	Meanings                 []Meaning            `json:"meanings"`
	Slug                     string               `json:"slug"`
	SpacedRepetitionSystemID int                  `json:"spaced_repetition_system_id"`
	AmalgamationSubjectIDs   []int                `json:"amalgamation_subject_ids,omitempty"`
	CharacterImages          []CharacterImage     `json:"character_images,omitempty"`
	ComponentSubjectIDs      []int                `json:"component_subject_ids,omitempty"`
	MeaningHint              string               `json:"meaning_hint,omitempty"`
	ReadingHint              string               `json:"reading_hint,omitempty"`
	ReadingMnemonic          string               `json:"reading_mnemonic,omitempty"`
	Readings                 []Reading            `json:"readings,omitempty"`
	VisuallySimilarIDs       []int                `json:"visually_similar_subject_ids,omitempty"`
	ContextSentences         []ContextSentence    `json:"context_sentences,omitempty"`
	PartsOfSpeech            []string             `json:"parts_of_speech,omitempty"`
	PronunciationAudios      []PronunciationAudio `json:"pronunciation_audios,omitempty"`
}

// Assignment tracks a user's SRS progress on one subject.
type Assignment struct {
	AvailableAt   *time.Time `json:"available_at"`
	BurnedAt      *time.Time `json:"burned_at"`
	CreatedAt     time.Time  `json:"created_at"`
	Hidden        bool       `json:"hidden"`
	PassedAt      *time.Time `json:"passed_at"`
	ResurrectedAt *time.Time `json:"resurrected_at"`
	SRSStage      int        `json:"srs_stage"`
	StartedAt     *time.Time `json:"started_at"`
	SubjectID     int        `json:"subject_id"`
	SubjectType   string     `json:"subject_type"`
	UnlockedAt    *time.Time `json:"unlocked_at"`
}

// ReviewStatistic aggregates a user's answer history for a subject.
type ReviewStatistic struct {
	CreatedAt            time.Time `json:"created_at"`
	Hidden               bool      `json:"hidden"`
	MeaningCorrect       int       `json:"meaning_correct"`
	MeaningCurrentStreak int       `json:"meaning_current_streak"`
	MeaningIncorrect     int       `json:"meaning_incorrect"`
	MeaningMaxStreak     int       `json:"meaning_max_streak"`
	PercentageCorrect    int       `json:"percentage_correct"`
	ReadingCorrect       int       `json:"reading_correct"`
	ReadingCurrentStreak int       `json:"reading_current_streak"`
	ReadingIncorrect     int       `json:"reading_incorrect"`
	ReadingMaxStreak     int       `json:"reading_max_streak"`
	SubjectID            int       `json:"subject_id"`
	SubjectType          string    `json:"subject_type"`
}

// StudyMaterial holds user notes and synonyms for a subject.
type StudyMaterial struct {
	CreatedAt       time.Time `json:"created_at"`
	Hidden          bool      `json:"hidden"`
	MeaningNote     *string   `json:"meaning_note"`
	MeaningSynonyms []string  `json:"meaning_synonyms"`
	ReadingNote     *string   `json:"reading_note"`
	SubjectID       int       `json:"subject_id"`
	SubjectType     string    `json:"subject_type"`
}

// LevelProgression records the timeline of a single level.
type LevelProgression struct {
	AbandonedAt *time.Time `json:"abandoned_at"`
	CompletedAt *time.Time `json:"completed_at"`
	CreatedAt   time.Time  `json:"created_at"`
	Level       int        `json:"level"`
	PassedAt    *time.Time `json:"passed_at"`
	StartedAt   *time.Time `json:"started_at"`
	UnlockedAt  *time.Time `json:"unlocked_at"`
}

// Review is a completed review record returned by POST /reviews.
type Review struct {
	AssignmentID             int       `json:"assignment_id"`
	CreatedAt                time.Time `json:"created_at"`
	EndingSRSStage           int       `json:"ending_srs_stage"`
	IncorrectMeaningAnswers  int       `json:"incorrect_meaning_answers"`
	IncorrectReadingAnswers  int       `json:"incorrect_reading_answers"`
	SpacedRepetitionSystemID int       `json:"spaced_repetition_system_id"`
	StartingSRSStage         int       `json:"starting_srs_stage"`
	SubjectID                int       `json:"subject_id"`
}

// ReviewResult is the full response of POST /reviews.
type ReviewResult struct {
	Resource[Review]
	ResourcesUpdated struct {
		Assignment      *Resource[Assignment]      `json:"assignment"`
		ReviewStatistic *Resource[ReviewStatistic] `json:"review_statistic"`
	} `json:"resources_updated"`
}

// ReviewInput is the body for creating a review.
type ReviewInput struct {
	AssignmentID            int        `json:"assignment_id,omitempty"`
	SubjectID               int        `json:"subject_id,omitempty"`
	IncorrectMeaningAnswers int        `json:"incorrect_meaning_answers"`
	IncorrectReadingAnswers int        `json:"incorrect_reading_answers"`
	CreatedAt               *time.Time `json:"created_at,omitempty"`
}

// StudyMaterialInput is the body for creating or updating study materials.
type StudyMaterialInput struct {
	SubjectID       int      `json:"subject_id,omitempty"`
	MeaningNote     *string  `json:"meaning_note,omitempty"`
	ReadingNote     *string  `json:"reading_note,omitempty"`
	MeaningSynonyms []string `json:"meaning_synonyms"`
}

// SRS stage boundaries.
const (
	StageLesson      = 0
	StageApprentice1 = 1
	StageApprentice4 = 4
	StageGuru1       = 5
	StageGuru2       = 6
	StageMaster      = 7
	StageEnlightened = 8
	StageBurned      = 9
)

// PrimaryMeaning returns the subject's primary meaning.
func (s *Subject) PrimaryMeaning() string {
	for _, m := range s.Meanings {
		if m.Primary {
			return m.Meaning
		}
	}
	if len(s.Meanings) > 0 {
		return s.Meanings[0].Meaning
	}
	return s.Slug
}

// PrimaryReading returns the subject's primary reading, if any.
func (s *Subject) PrimaryReading() string {
	for _, r := range s.Readings {
		if r.Primary {
			return r.Reading
		}
	}
	if len(s.Readings) > 0 {
		return s.Readings[0].Reading
	}
	return ""
}

// Glyph returns the characters of the subject, or "" for image-only radicals.
func (s *Subject) Glyph() string {
	if s.Characters == nil {
		return ""
	}
	return *s.Characters
}
