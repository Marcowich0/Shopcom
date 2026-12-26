package store

import "time"

// Project is something that Marc buys things for.
type Project struct {
	ID        int64
	Name      string
	CreatedAt time.Time
}

func scanProject(scan func(...any) error) (Project, error) {
	var p Project
	err := scan(&p.ID, &p.Name, ms{&p.CreatedAt})
	return p, err
}

// Projects returns every project, oldest first.
func (t *Tx) Projects() ([]Project, error) {
	return list(t, scanProject, `SELECT id, name, created_at FROM projects ORDER BY id`)
}

// AddProject adds p and returns its ID.
func (t *Tx) AddProject(p Project) (int64, error) {
	return t.insert(`INSERT INTO projects (name, created_at) VALUES (?, ?)`, p.Name, at(p.CreatedAt))
}

// RenameProject changes the name of a project.
func (t *Tx) RenameProject(id int64, name string) error {
	return t.change(`UPDATE projects SET name = ? WHERE id = ?`, name, id)
}

// DeleteProject removes a project. Its items and purchases stay, without a project.
func (t *Tx) DeleteProject(id int64) error {
	return t.change(`DELETE FROM projects WHERE id = ?`, id)
}
