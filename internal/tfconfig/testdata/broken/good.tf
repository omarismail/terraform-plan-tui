variable "kept" {
  default = 1
}

resource "random_pet" "survivor" {
  length = var.kept
}
