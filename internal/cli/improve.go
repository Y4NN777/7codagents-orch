package cli

import (
	"github.com/Y4NN777/7codagents-orch/internal/contextpack"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/skill"
)

// Recompute feedback for both preview and apply. Never accept an arbitrary
// evidence label on the mission-bound path.
func missionImprove(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission improve")
	id := fs.String("id", "", "mission")
	suite := fs.String("suite", "", "matched review cases")
	r := skill.Request{Action: "promote"}
	fs.StringVar(&r.Name, "name", "", "skill name")
	fs.StringVar(&r.Profile, "profile", "", "managed profile")
	fs.StringVar(&r.Source, "source", "", "candidate package")
	fs.StringVar(&r.Evidence, "receipt", "", "failed verification receipt")
	fs.StringVar(&r.Approval, "approve", "", "exact approval from preview")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	if !mission.ValidID(*id) || r.Name == "" || r.Profile == "" || r.Source == "" || r.Evidence == "" || *suite == "" {
		return nil, usagef("improve requires --id --name --profile --source --suite --receipt")
	}
	var err error
	r.Suite, err = readSuite(*suite)
	if err != nil {
		return nil, err
	}
	feedback, err := missionFeedback(open, []string{"--id", *id})
	if err != nil {
		return nil, err
	}
	for _, finding := range feedback.(map[string]any)["skills"].([]skillFinding) {
		if finding.Receipt == r.Evidence && finding.Skill == contextpack.SkillInputID(r.Name) && finding.Status == "failed" && finding.Instructions != "" {
			r.Instructions = finding.Instructions
			preview, e := skill.Change(r)
			if e != nil {
				return nil, skillError(e)
			}
			return preview, nil
		}
	}
	return nil, skillError(skill.ErrConflict)
}
