variable "app_name" {
  type    = string
  default = "demo"

  validation {
    condition     = length(var.app_name) > 0
    error_message = "app_name must not be empty"
  }
}

variable "region" {
  type        = string
  description = "deploy region"
  default     = "us-east-1"
}

variable "port" {
  type = number
}
