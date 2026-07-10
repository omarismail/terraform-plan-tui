# leading comment stays
variable "app_name" {
  type = string # inline comment stays
}

locals {
  # local comment stays
  greeting = "hello ${var.app_name}"
  count_of = 3
}

resource "random_pet" "name" {
  length = 2

  keepers = {
    seed = local.greeting
  }
}
