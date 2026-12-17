package dto

type StartRequest struct {
	MainFile string `json:"main_file" binding:"required"`
}
type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
