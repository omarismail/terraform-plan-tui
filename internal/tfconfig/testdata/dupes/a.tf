variable "region" {
  default = "us-east-1"
}

resource "random_pet" "name" {
  length = 2
}
