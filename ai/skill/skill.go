// Package skill 按根目录读取 skill。不经过工具也能用。
// Package skill reads skills from root directories. It can be used without a tool.
package skill

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Reader 按根目录读取 skill。Roots 的每个子目录是一份 skill，名字是子目录名。入口是其中的 SKILL.md。
// 正文是说明，没有格式限制。目录里的其他文件，例如 scripts、references、assets，不在这里读取，也不在这里执行。
// 空字符串的根目录跳过。读不到的根目录跳过。同名时后出现的留下。
// Catalog 是目录，每行一个名字和一句说明。description 读不到就是空，空的不出现。一份都没有时返回空字符串。
// Read 只列出子目录，再读被点名的那一个 SKILL.md。没有说明的不能读取。没有这个子目录，或这次读文件失败时返回错误。
// 结果第一行是 Base directory for this skill: 加上该 skill 的目录路径，后面是 SKILL.md 去掉 frontmatter 的正文。没有 frontmatter 时用整个文件。
// Catalog 和 Read 会被多个调用方并发使用，每次都重新读取目录。
// Reader reads skills from root directories. Each subdirectory of a root is one skill, and its name is the directory name. Its entry is the SKILL.md inside it.
// The body is the instruction text and has no format restriction. Other files in the directory, such as scripts, references, and assets, are neither read nor executed here.
// An empty root is skipped. A root that cannot be read is skipped. The same name keeps the later skill.
// Catalog is one name and one description per line. A description that cannot be read is empty, and an empty description is absent. No listed description returns an empty string.
// Read lists only the subdirectories, then reads the SKILL.md of the named one. A skill with no description cannot be read. An unknown subdirectory or a file read that fails this time returns an error.
// The first line is "Base directory for this skill: " followed by that skill's directory path, then the SKILL.md body without its frontmatter. A file without frontmatter is used whole.
// Catalog and Read may run concurrently, and each call reads the directories again.
type Reader struct {
	Roots []string
}

// Catalog 返回这批 skill 的目录。
// Catalog returns the catalog of these skills.
func (s Reader) Catalog() string {
	var text strings.Builder
	for _, item := range s.entries() {
		if item.description == "" {
			continue
		}
		if text.Len() == 0 {
			text.WriteString("Skills:")
		}
		text.WriteByte('\n')
		text.WriteString(item.name)
		text.WriteString(": ")
		text.WriteString(item.description)
	}
	return text.String()
}

// Read 返回被点名的 skill 正文。
// Read returns the named skill's text.
func (s Reader) Read(name string) (string, error) {
	for i := len(s.Roots) - 1; i >= 0; i-- {
		root := strings.TrimSpace(s.Roots[i])
		if root == "" {
			continue
		}
		for _, dirName := range childDirs(root) {
			if dirName != name {
				continue
			}
			dir := filepath.Join(root, dirName)
			data, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
			if err != nil {
				return "", err
			}
			fields, body, ok := splitFrontmatter(data)
			if !ok || fields["description"] == "" {
				return "", fmt.Errorf("skill not found")
			}
			return "Base directory for this skill: " + dir + "\n" + body, nil
		}
	}
	return "", fmt.Errorf("skill not found")
}

type entry struct {
	name        string
	description string
	dir         string
}

func (s Reader) entries() []entry {
	order := make([]string, 0)
	byName := make(map[string]entry)
	for _, root := range s.Roots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		for _, name := range childDirs(root) {
			dir := filepath.Join(root, name)
			item := entry{name: name, description: readDescription(dir), dir: dir}
			if _, exists := byName[name]; !exists {
				order = append(order, name)
			}
			byName[name] = item
		}
	}
	out := make([]entry, 0, len(order))
	for _, name := range order {
		out = append(out, byName[name])
	}
	return out
}

func childDirs(root string) []string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		info, err := os.Stat(filepath.Join(root, entry.Name()))
		if err != nil || !info.IsDir() {
			continue
		}
		names = append(names, entry.Name())
	}
	return names
}

func readDescription(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return ""
	}
	fields, _, ok := splitFrontmatter(data)
	if !ok {
		return ""
	}
	return fields["description"]
}

// 按行读取。\n 和 \r\n 都是行尾。空行忽略。第一个有内容的行必须正好是 ---，否则没有 frontmatter。之后以 --- 开头的行结束，这一行 --- 后面的文字接上剩余内容作为正文。
// Lines are read with either \n or \r\n. Blank lines are ignored. The first line with content must be exactly ---, or there is no frontmatter. A later line that starts with --- ends it, and the text after --- on that line plus the remainder is the body.
func splitFrontmatter(data []byte) (fields map[string]string, body string, ok bool) {
	rest := string(data)
	opened := false
	fields = map[string]string{}
	for rest != "" {
		line, sep, next := rest, "", ""
		if i := strings.IndexByte(rest, '\n'); i >= 0 {
			line, sep, next = rest[:i], "\n", rest[i+1:]
			if strings.HasSuffix(line, "\r") {
				line, sep = strings.TrimSuffix(line, "\r"), "\r\n"
			}
		} else {
			line = strings.TrimSuffix(line, "\r")
		}
		rest = next
		if strings.TrimSpace(line) == "" {
			continue
		}
		if !opened {
			if line != "---" {
				return nil, "", false
			}
			opened = true
			continue
		}
		if strings.HasPrefix(line, "---") {
			return fields, line[len("---"):] + sep + next, true
		}
		key, value, isField := scalarField(line)
		if isField {
			fields[key] = value
		}
	}
	return nil, "", false
}

func scalarField(line string) (key, value string, ok bool) {
	if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' {
		return "", "", false
	}
	colon := strings.IndexByte(line, ':')
	if colon <= 0 {
		return "", "", false
	}
	key = line[:colon]
	return key, strings.TrimSpace(line[colon+1:]), true
}
