package utils

import "encoding/json"

func ConvertByJSON[T any](source any) (T, error) {
	var target T
	data, err := json.Marshal(source)
	if err != nil {
		return target, err
	}
	err = json.Unmarshal(data, &target)
	return target, err
}
