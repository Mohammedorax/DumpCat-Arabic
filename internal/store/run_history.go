package store

import "slices"

// RunLink contains only the ancestor fields shown in the run detail view.
type RunLink struct {
	DirName string `json:"dir_name"`
	ID      int64  `json:"id"`
	Status  string `json:"status"`
	Type    string `json:"type"`
}

// RunHistory keeps the already loaded run and up to 499 parents, oldest
// first. Like the previous detail view, stop at a missing or unreadable link.
// This display-only traversal is separate from restore planning.
func (s *Store) RunHistory(run *Run) []RunLink {
	chain := []RunLink{{ID: run.ID, DirName: run.DirName, Status: run.Status, Type: run.Type}}
	if run.ParentID == nil {
		return chain
	}
	rows, err := s.db.Query(`WITH RECURSIVE parents(id,parent_id,dir_name,status,type,depth) AS (
 SELECT id,parent_id,dir_name,status,type,1 FROM runs WHERE id=?
 UNION ALL
 SELECT r.id,r.parent_id,r.dir_name,r.status,r.type,p.depth+1
 FROM runs r JOIN parents p ON r.id=p.parent_id WHERE p.depth<499
 ) SELECT id,dir_name,status,type FROM parents ORDER BY depth`, *run.ParentID)
	if err != nil {
		return chain
	}
	defer rows.Close()
	for rows.Next() {
		var item RunLink
		if err := rows.Scan(&item.ID, &item.DirName, &item.Status, &item.Type); err != nil {
			break
		}
		chain = append(chain, item)
	}
	slices.Reverse(chain)
	return chain
}
